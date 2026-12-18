// Package ingest 提供受限目录、按字节续读与完整行提交。
package ingest

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxLine       = 16 << 20
	earlySkipSize = 256 << 10
)

type Parser interface {
	Restore([]string, func(int64) ([]byte, error)) error
	// 返回错误时不得推进状态，读取器会先提交此前已经确认的行。
	Line([]byte, int64) (*Sample, string, error)
	State() []string
}
type JSONL struct {
	Info   core.Descriptor
	New    func() Parser
	Select Selector
	// 只有来源能从行首确认该行与用量、身份、状态都无关时，才可流式丢弃超长正文。
	SkipLarge func(prefix []byte) bool
}

func (a JSONL) Descriptor() core.Descriptor { return a.Info }
func (a JSONL) Scan(ctx context.Context, r core.Root, s agent.Sink) error {
	selectFile := a.Select
	if selectFile == nil {
		selectFile = func(_ *os.Root, path string, dir bool) (bool, error) {
			return dir || strings.HasSuffix(strings.ToLower(path), ".jsonl"), nil
		}
	}
	return Walk(ctx, r, selectFile, func(file File) error {
		return a.ScanFile(ctx, s, file)
	})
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

// 已跳过的完整行只返回实际字节数。没有换行符时绝不确认进度。
func line(ctx context.Context, rd *bufio.Reader, skipLarge func([]byte) bool) ([]byte, int64, error) {
	var b []byte
	for {
		part, e := rd.ReadSlice(10)
		total := len(b) + len(part)
		if skipLarge != nil && e == bufio.ErrBufferFull && total >= earlySkipSize {
			prefix := b
			if len(prefix) == 0 {
				prefix = part
			}
			if skipLarge(prefix[:min(len(prefix), 4096)]) {
				n, err := discardLine(ctx, rd, b, part, e)
				return nil, n, err
			}
		}
		if total > maxLine {
			prefix := b
			if len(prefix) == 0 {
				prefix = part
			}
			if skipLarge == nil || !skipLarge(prefix[:min(len(prefix), 4096)]) {
				return nil, 0, core.Code("RESOURCE_LIMIT")
			}
			n, err := discardLine(ctx, rd, b, part, e)
			return nil, n, err
		}
		if e == nil && len(b) == 0 {
			return part, int64(len(part)), nil
		}
		if e != nil && e != bufio.ErrBufferFull {
			return nil, 0, e
		}
		b = append(b, part...)
		if e == nil {
			return b, int64(len(b)), nil
		}
	}
}

func discardLine(ctx context.Context, rd *bufio.Reader, b, part []byte, err error) (int64, error) {
	size := int64(len(b))
	for {
		if e := ctx.Err(); e != nil {
			return 0, e
		}
		if err != nil && err != bufio.ErrBufferFull {
			return 0, err
		}
		size += int64(len(part))
		b = append(b, part...)
		end := len(b)
		// 多字节字符可能横跨两个缓冲区。只留下尚未读完的最后一个字符。
		if err == bufio.ErrBufferFull {
			i := end - 1
			for i > 0 && end-i < utf8.UTFMax && !utf8.RuneStart(b[i]) {
				i--
			}
			if !utf8.FullRune(b[i:]) {
				end = i
			}
		}
		if !utf8.Valid(b[:end]) {
			return 0, core.Code("BAD_FORMAT")
		}
		if err == nil {
			return size, nil
		}
		b = append(b[:0], b[end:]...)
		part, err = rd.ReadSlice(10)
	}
}
func clean(b []byte, pos int64) []byte {
	if pos == 0 {
		b = bytes.TrimPrefix(b, []byte{239, 187, 191})
	}
	return bytes.TrimSpace(b)
}

// 只复用固定大小的读缓冲。归还时覆盖缓冲并解除对原文件的引用。
var scanBuffers = sync.Pool{New: func() any { return bufio.NewReaderSize(nil, 65536) }}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func borrowBuffer(input io.Reader) *bufio.Reader {
	r := scanBuffers.Get().(*bufio.Reader)
	r.Reset(input)
	return r
}
func releaseBuffer(r *bufio.Reader) {
	r.Reset(zeroReader{})
	_, _ = r.Peek(r.Size())
	r.Reset(nil)
	scanBuffers.Put(r)
}

// ScanFile 按完整行续读一个明文文件，供混合存储的来源在选定文件后调用。
func (a JSONL) ScanFile(ctx context.Context, s agent.Sink, file File) (retErr error) {
	f, size, src := file.File, file.Size, file.Source
	cache := statCacheFrom(ctx)
	stamp := FileStamp{Size: size, ModTimeNs: file.ModTime}
	if cache != nil && stamp.ModTimeNs > 0 && cache.Match(src, stamp, time.Now()) {
		if t, ok := s.(Toucher); ok {
			t.Touch(src)
		}
		return nil
	}
	defer func() {
		if cache == nil || stamp.ModTimeNs == 0 {
			return
		}
		// 派生代依赖之前的边界链。只 Touch 初始代会把有效的后续游标误删。
		if retErr == nil && src.Generation == file.Source.Generation {
			cache.Record(file.Source, stamp)
		} else {
			cache.Delete(file.Source)
		}
	}()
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
	parser := a.New()
	if cp.Cursor != nil {
		e = parser.Restore(cp.Cursor.State[1:], func(offset int64) ([]byte, error) {
			if offset < 0 || offset >= at {
				return nil, core.Code("INCOMPATIBLE_STATE")
			}
			b, _, e := line(ctx, bufio.NewReader(io.NewSectionReader(f, offset, at-offset)), nil)
			return clean(b, offset), e
		})
		if e != nil {
			return core.Code("INCOMPATIBLE_STATE")
		}
	}
	rd := borrowBuffer(io.NewSectionReader(f, at, size-at))
	defer releaseBuffer(rd)
	var batch core.Batch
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
		cp, e = s.Commit(batch)
		batch = core.Batch{}
		return e
	}
	for {
		if e = ctx.Err(); e != nil {
			return e
		}
		b, n, e := line(ctx, rd, a.SkipLarge)
		if errors.Is(e, io.EOF) {
			return flush()
		}
		if e != nil {
			if err := flush(); err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e == core.Code("RESOURCE_LIMIT") || e == core.Code("BAD_FORMAT") {
				return e
			}
			return core.Denied
		}
		raw := clean(b, at)
		var ev *Sample
		var code string
		if !utf8.Valid(raw) {
			e = core.Code("BAD_FORMAT")
		} else if b != nil {
			ev, code, e = parser.Line(raw, at)
		}
		if e != nil {
			if err := flush(); err != nil {
				return err
			}
			return e
		}
		Add(&batch, ev, code)
		at += n
		if len(batch.Events) >= 256 || at-cp.Cursor.Offset() >= 1<<20 {
			if e = flush(); e != nil {
				return e
			}
		}
	}
}

// Lines 读取一个快照中的完整 JSONL 行，沿用增量读取器的行长和编码限制。
// 只在最终换行符后确认记录，写入中的末行留给下一个快照。
func Lines(ctx context.Context, input io.Reader, consume func([]byte) error) error {
	return (JSONL{}).Lines(ctx, input, consume)
}

// Lines 与明文路径共享超长行筛选规则。被确认可跳过的行不交给解析器。
func (a JSONL) Lines(ctx context.Context, input io.Reader, consume func([]byte) error) error {
	rd := borrowBuffer(input)
	defer releaseBuffer(rd)
	var at int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, n, err := line(ctx, rd, a.SkipLarge)
		if err == io.EOF {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == core.Code("RESOURCE_LIMIT") {
			return err
		}
		if err != nil || !utf8.Valid(b) {
			return core.Code("BAD_FORMAT")
		}
		if b != nil {
			if err := consume(clean(b, at)); err != nil {
				return err
			}
		}
		at += n
	}
}
