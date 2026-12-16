// Package dsh 读取 DeepSeek Harness 内置后端的会话日志。
package dsh

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
	"github.com/realli07kkk/tokquill/internal/platform"
)

type Adapter struct{}

func (Adapter) Descriptor() core.Descriptor {
	return core.Descriptor{ID: "builtin.deepseek-harness", Version: "0.1.0", Identity: 1, State: 1}
}

var logName = regexp.MustCompile(`^session(?:\.v([1-9][0-9]*))?\.jsonl(?:\.zstd)?$`)

// 每次格式迁移都会保留旧文件，按版本号选取最高一代，拒绝同代两种编码。
func latest(root *os.Root, dir string) (string, int, error) {
	list, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return "", 0, core.Denied
	}
	chosen, version := "", -1
	for _, entry := range list {
		match := logName.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		info, err := entry.Info()
		if err != nil || platform.IsLink(info) || !info.Mode().IsRegular() {
			return "", 0, core.Denied
		}
		v := 0
		if match[1] != "" {
			v, err = strconv.Atoi(match[1])
			if err != nil || v > 4 {
				return "", 0, core.Code("UNSUPPORTED_SOURCE")
			}
		}
		if v > version {
			chosen, version = entry.Name(), v
		} else if v == version {
			chosen = ""
		}
	}
	if chosen == "" {
		return "", 0, core.Code("AMBIGUOUS_ID")
	}
	return chosen, version, nil
}

func (Adapter) Scan(ctx context.Context, root core.Root, sink agent.Sink) error {
	var parent, chosen string
	var version int
	selectLog := func(root *os.Root, name string, dir bool) (bool, error) {
		if dir {
			return strings.Count(name, "/") < 2 && !strings.HasPrefix(path.Base(name), "."), nil
		}
		if !logName.MatchString(path.Base(name)) {
			return false, nil
		}
		if dir := path.Dir(name); dir != parent {
			parent = dir
			var err error
			chosen, version, err = latest(root, dir)
			if err != nil {
				return false, err
			}
		}
		return path.Base(name) == chosen, nil
	}
	return ingest.Walk(ctx, root, selectLog, func(file ingest.File) error {
		return ingest.FileSnapshot(ctx, file, sink, func(emit ingest.Emit) error {
			var input io.Reader = io.NewSectionReader(file.File, 0, file.Size)
			if strings.HasSuffix(file.Path, ".zstd") {
				decoder, err := zstd.NewReader(input, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
				if err != nil {
					return core.Code("BAD_FORMAT")
				}
				defer decoder.Close()
				input = decoder
			}
			// 先完整解码并核验校验和，不能将损坏帧的中间输出写入宿主。
			reader := &io.LimitedReader{R: input, N: 1 << 30}
			p := parser{version: version}
			if err := ingest.Lines(ctx, reader, p.line); err != nil {
				return err
			}
			if reader.N == 0 {
				return core.Code("RESOURCE_LIMIT")
			}
			return p.finish(emit)
		})
	})
}
