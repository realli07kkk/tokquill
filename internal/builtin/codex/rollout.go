package codex

import (
	"bytes"
	"context"
	"encoding/json"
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
		Info:      core.Descriptor{ID: "builtin.codex", Version: "0.1.4", Identity: 1, State: 2, CompatibleState: 1},
		New:       func() ingest.Parser { return &parser{} },
		SkipLarge: largeMetadata,
	}}
}

// 只按写入端的顶层字段顺序识别大消息，不能靠正文里碰巧出现的 type 判定。
func largeMetadata(prefix []byte) bool {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(prefix, []byte("\xef\xbb\xbf"))))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return false
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return false
		}
		value, err := d.Token()
		if err != nil {
			return false
		}
		switch key {
		case "timestamp", "ordinal":
			if _, nested := value.(json.Delim); nested {
				return false
			}
		case "type":
			switch value {
			case "response_item", "world_state", "compacted", "inter_agent_communication", "retained_context", "realtime_item":
				return true
			case "event_msg":
				// 只有 payload.type 能区分同为 event_msg 的用户消息与用量快照。
				for _, want := range []any{"payload", json.Delim('{'), "type"} {
					if t, err := d.Token(); err != nil || t != want {
						return false
					}
				}
				t, err := d.Token()
				kind, ok := t.(string)
				return err == nil && ok && kind != "" && kind != "token_count"
			}
			return false
		default:
			return false
		}
	}
	return false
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
			err = a.Lines(ctx, reader, func(line []byte) error {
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
