// Package ingest 提供受限目录、按字节续读与完整行提交。
package ingest

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxLine = 16 << 20

type Parser interface {
	Restore([]string, func(int64) ([]byte, error)) error
	// 返回错误时不得推进状态，读取器会先提交此前已经确认的行。
	Line([]byte, int64) (*core.Event, string, error)
	State() []string
}
type JSONL struct {
	Info core.Descriptor
	New  func() Parser
}

func (a JSONL) Descriptor() core.Descriptor { return a.Info }
func (a JSONL) Scan(ctx context.Context, r core.Root, s agent.Sink) error {
	root, e := os.OpenRoot(r.Path)
	if e != nil {
		return core.Denied
	}
	defer root.Close()
	seen := map[string]bool{}
	var partial error
	e = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			partial = core.Denied
			return nil
		}
		st, e := entry.Info()
		if e != nil {
			partial = core.Denied
			return nil
		}
		if platform.IsLink(st) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !st.Mode().IsRegular() || !strings.HasSuffix(strings.ToLower(path), ".jsonl") {
			return nil
		}
		f, e := root.Open(filepath.FromSlash(path))
		if e != nil {
			partial = core.Denied
			return nil
		}
		defer f.Close()
		info, e := f.Stat()
		if e != nil || !os.SameFile(info, st) || !info.Mode().IsRegular() {
			partial = core.Denied
			return nil
		}
		identity, e := fileID(f, info)
		if e != nil {
			partial = core.Denied
			return nil
		}
		if seen[identity] {
			return nil
		}
		seen[identity] = true
		e = scanFile(ctx, s, f, info.Size(), core.Source{Key: core.Key(path), Generation: identity, Role: "usage"}, a.New)
		if e == core.Code("BAD_FORMAT") || e == core.Code("UNSUPPORTED_SOURCE") || e == core.Code("RESOURCE_LIMIT") || e == core.Denied || e == core.Code("AMBIGUOUS_ID") {
			partial = e
			return nil
		}
		return e
	})
	if e != nil {
		return e
	}
	return partial
}

// 只保存已读边界和文件开头的摘要。轮转或边界变化时进入另一代，留给事件键去重。
func boundary(f *os.File, at int64) (string, error) {
	n := min(at, int64(4096))
	b := make([]byte, n*2)
	if _, e := f.ReadAt(b[:n], 0); e != nil {
		return "", core.Denied
	}
	if _, e := f.ReadAt(b[n:], at-n); e != nil {
		return "", core.Denied
	}
	return core.Hash(b), nil
}
func line(rd *bufio.Reader) ([]byte, error) {
	var b []byte
	for {
		part, e := rd.ReadSlice(10)
		if len(b)+len(part) > maxLine {
			return nil, core.Code("RESOURCE_LIMIT")
		}
		if e == nil && len(b) == 0 {
			return part, nil
		}
		if e != nil && e != bufio.ErrBufferFull {
			return nil, e
		}
		b = append(b, part...)
		if e == nil {
			return b, nil
		}
	}
}
func clean(b []byte, pos int64) []byte {
	if pos == 0 {
		b = bytes.TrimPrefix(b, []byte{239, 187, 191})
	}
	return bytes.TrimSpace(b)
}
func scanFile(ctx context.Context, s agent.Sink, f *os.File, size int64, src core.Source, newParser func() Parser) error {
	var cp core.Checkpoint
	var e error
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		cp, e = s.Open(src)
		if e != nil {
			return e
		}
		if cp.Cursor == nil {
			break
		}
		at := cp.Cursor.Offset()
		if len(cp.Cursor.State) < 1 {
			s.End()
			return core.Code("INCOMPATIBLE_STATE")
		}
		h, err := boundary(f, min(size, at))
		if err != nil {
			s.End()
			return err
		}
		if at <= size && h == cp.Cursor.State[0] {
			break
		}
		if e = s.End(); e != nil {
			return e
		}
		src.Generation = core.Key(src.Generation, cp.Cursor.State[0])
	}
	defer s.End()
	at := cp.Cursor.Offset()
	if at == size {
		return nil
	}
	parser := newParser()
	if cp.Cursor != nil {
		e = parser.Restore(cp.Cursor.State[1:], func(offset int64) ([]byte, error) {
			if offset < 0 || offset >= at {
				return nil, core.Code("INCOMPATIBLE_STATE")
			}
			b, e := line(bufio.NewReader(io.NewSectionReader(f, offset, at-offset)))
			return clean(b, offset), e
		})
		if e != nil {
			return core.Code("INCOMPATIBLE_STATE")
		}
	}
	rd := bufio.NewReaderSize(io.NewSectionReader(f, at, size-at), 65536)
	var batch core.Batch
	diag := map[string]int64{}
	flush := func() error {
		if at == cp.Cursor.Offset() {
			return nil
		}
		h, e := boundary(f, at)
		if e != nil {
			return e
		}
		batch.Rev = cp.Rev
		batch.Cursor = &core.Cursor{Position: strconv.FormatInt(at, 10), State: append([]string{h}, parser.State()...)}
		for k, v := range diag {
			batch.Diagnostics = append(batch.Diagnostics, core.Diagnostic{Code: k, Count: v})
		}
		cp, e = s.Commit(batch)
		batch = core.Batch{}
		clear(diag)
		return e
	}
	for {
		if e = ctx.Err(); e != nil {
			return e
		}
		b, e := line(rd)
		if errors.Is(e, io.EOF) {
			return flush()
		}
		if e != nil {
			if err := flush(); err != nil {
				return err
			}
			if e == core.Code("RESOURCE_LIMIT") {
				return e
			}
			return core.Denied
		}
		raw := clean(b, at)
		var ev *core.Event
		var code string
		if !utf8.Valid(raw) {
			e = core.Code("BAD_FORMAT")
		} else {
			ev, code, e = parser.Line(raw, at)
		}
		if e != nil {
			if err := flush(); err != nil {
				return err
			}
			return e
		}
		if code != "" {
			diag[code]++
		}
		if ev != nil {
			batch.Events = append(batch.Events, *ev)
		}
		at += int64(len(b))
		if len(batch.Events) >= 256 || at-cp.Cursor.Offset() >= 1<<20 {
			if e = flush(); e != nil {
				return e
			}
		}
	}
}
