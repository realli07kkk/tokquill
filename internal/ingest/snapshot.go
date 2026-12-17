package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
)

// Emit 只向宿主传递已提取的请求与固定诊断码，不保存原始行。
type Emit func(*Sample, string) error

var changedPrefix = errors.New("changed prefix")

// Snapshot 用于不能按字节续读的可变来源。游标保存已确认的记录数和前缀摘要。
// 整个快照不变时跳过解析。前缀不变只提交增量，旧行被更新或删除时重读并由
// 宿主按稳定事件键去重、检测冲突。读取函数必须可重入、顺序确定。
func Snapshot(ctx context.Context, sink agent.Sink, source core.Source, stamp string, stable func() bool, read func(Emit) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cp, err := sink.Open(source)
	if err != nil {
		return err
	}
	defer sink.End()
	var skip int64
	var prefix string
	if cp.Cursor != nil {
		state := cp.Cursor.State
		if len(state) != 3 || state[0] != "0" && !core.Digest(state[0]) || !core.Digest(state[2]) {
			return core.Code("INCOMPATIBLE_STATE")
		}
		skip, err = strconv.ParseInt(state[1], 10, 64)
		if err != nil || skip < 0 {
			return core.Code("INCOMPATIBLE_STATE")
		}
		if !stable() {
			return core.Code("SOURCE_CHANGED")
		}
		if state[0] == stamp {
			return nil
		}
		prefix = state[2]
	}

	for {
		h := sha256.New()
		enc := json.NewEncoder(h)
		digest := func() string { return hex.EncodeToString(h.Sum(nil)) }
		var count int64
		var batch core.Batch
		flush := func(done string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !stable() {
				return core.Code("SOURCE_CHANGED")
			}
			batch.Rev = cp.Rev
			batch.Cursor = &core.Cursor{Position: strconv.FormatInt(cp.Rev+1, 10), State: []string{done, strconv.FormatInt(count, 10), digest()}}
			cp, err = sink.Commit(batch)
			batch = core.Batch{}
			return err
		}
		err = read(func(sample *Sample, issue string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if sample == nil && issue == "" {
				return nil
			}
			if len(batch.Events) >= 256 {
				if err := flush("0"); err != nil {
					return err
				}
			}
			if enc.Encode(sample) != nil || enc.Encode(issue) != nil {
				return core.Internal
			}
			count++
			if count <= skip {
				if count == skip && digest() != prefix {
					return changedPrefix
				}
				return nil
			}
			Add(&batch, sample, issue)
			return nil
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == changedPrefix || err == nil && count < skip {
			if !stable() {
				return core.Code("SOURCE_CHANGED")
			}
			skip = 0
			continue
		}
		if err != nil {
			return err
		}
		return flush(stamp)
	}
}

// FileSnapshot 为压缩流等不能直接定位记录边界的文件提供快照检查。
func FileSnapshot(ctx context.Context, file File, sink agent.Sink, read func(Emit) error) error {
	info, err := file.Stat()
	if err != nil || info.Size() != file.Size {
		return core.Code("SOURCE_CHANGED")
	}
	cache := statCacheFrom(ctx)
	stampMeta := FileStamp{Size: info.Size(), ModTimeNs: info.ModTime().UnixNano()}
	if cache != nil && cache.Match(file.Source, stampMeta, time.Now()) {
		if t, ok := sink.(Toucher); ok {
			t.Touch(file.Source)
		}
		return nil
	}
	stamp, err := fingerprint(file.File, info)
	if err != nil {
		return err
	}
	err = Snapshot(ctx, sink, file.Source, stamp, func() bool {
		st, err := file.Root.Lstat(filepath.FromSlash(file.Path))
		return err == nil && os.SameFile(st, info) && st.Size() == info.Size() && st.ModTime().Equal(info.ModTime())
	}, read)
	if cache != nil {
		if err == nil {
			cache.Record(file.Source, stampMeta)
		} else {
			cache.Delete(file.Source)
		}
	}
	return err
}

func fingerprint(f *os.File, info os.FileInfo) (string, error) {
	h, err := boundary(f, info.Size())
	if err != nil {
		return "", err
	}
	return core.Key(h, strconv.FormatInt(info.Size(), 10), strconv.FormatInt(info.ModTime().UnixNano(), 10)), nil
}
