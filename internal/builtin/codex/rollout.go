package codex

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
)

type adapter struct{ ingest.JSONL }

func Adapter() adapter {
	return adapter{ingest.JSONL{
		Info: core.Descriptor{ID: "builtin.codex", Version: "0.1.3", Identity: 1, State: 2, CompatibleState: 1},
		New:  func() ingest.Parser { return &parser{} },
	}}
}

func selectRollout(root *os.Root, name string, dir bool) (bool, error) {
	if dir || strings.HasSuffix(strings.ToLower(name), ".jsonl") {
		return true, nil
	}
	if !strings.HasPrefix(path.Base(name), "rollout-") || !strings.HasSuffix(name, ".jsonl.zst") {
		return false, nil
	}
	// 上游压缩与恢复期间可能同时保留两份，优先读可追加的明文。
	_, err := root.Lstat(filepath.FromSlash(strings.TrimSuffix(name, ".zst")))
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, core.Denied
	}
	return false, nil
}

func (a adapter) Scan(ctx context.Context, root core.Root, sink agent.Sink) error {
	return ingest.Walk(ctx, root, selectRollout, func(file ingest.File) error {
		if !strings.HasSuffix(file.Path, ".zst") {
			return a.ScanFile(ctx, sink, file)
		}
		return ingest.FileSnapshot(ctx, file, sink, func(emit ingest.Emit) error {
			decoder, err := zstd.NewReader(io.NewSectionReader(file.File, 0, file.Size),
				zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
			if err != nil {
				return core.Code("BAD_FORMAT")
			}
			defer decoder.Close()
			// 冷文件不能按字节恢复。校验全部压缩帧后才提交，内存中只暂存用量和诊断。
			type result struct {
				sample *ingest.Sample
				code   string
			}
			var pending []result
			p := a.New()
			reader := &io.LimitedReader{R: decoder, N: 1 << 30}
			err = ingest.Lines(ctx, reader, func(line []byte) error {
				sample, code, err := p.Line(line, 0)
				if err != nil || sample == nil && code == "" {
					return err
				}
				if len(pending) >= 100000 {
					return core.Code("RESOURCE_LIMIT")
				}
				pending = append(pending, result{sample, code})
				return nil
			})
			if err != nil {
				return err
			}
			if reader.N == 0 {
				return core.Code("RESOURCE_LIMIT")
			}
			for _, v := range pending {
				if err := emit(v.sample, v.code); err != nil {
					return err
				}
			}
			return nil
		})
	})
}
