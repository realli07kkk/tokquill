package ingest

import (
	"context"
	"sync"
	"time"

	"github.com/realli07kkk/tokquill/internal/core"
)

// FileStamp 记录已确认未变更文件的元数据，用于进程内快速跳过静止历史文件。
type FileStamp struct {
	Size         int64
	ModTimeNs    int64
	HasWAL       bool
	WALSize      int64
	WALModTimeNs int64
}

// Toucher 由支持在跳过重读时登记已见来源的 Sink 实现，保证游标回收不会误删静止文件。
type Toucher interface {
	Touch(core.Source)
}

// StatCache 仅在单进程内存中缓存近期已核验的文件状态，不落盘，重启或重放后自动失效。
type StatCache struct {
	mu      sync.Mutex
	entries map[[2]string]FileStamp
}

func NewStatCache() *StatCache {
	return &StatCache{entries: make(map[[2]string]FileStamp)}
}

// Match 仅对修改时间距今超过 2 秒的静止文件启用快速跳过，规避文件系统时间戳粒度竞争。
func (c *StatCache) Match(src core.Source, stamp FileStamp, now time.Time) bool {
	if c == nil {
		return false
	}
	cutoff := now.Add(-2 * time.Second).UnixNano()
	if stamp.ModTimeNs > cutoff || (stamp.HasWAL && stamp.WALModTimeNs > cutoff) {
		return false
	}
	c.mu.Lock()
	prev, ok := c.entries[[2]string{src.Key, src.Generation}]
	c.mu.Unlock()
	return ok && prev == stamp
}

func (c *StatCache) Record(src core.Source, stamp FileStamp) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries[[2]string{src.Key, src.Generation}] = stamp
	c.mu.Unlock()
}

func (c *StatCache) Delete(src core.Source) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.entries, [2]string{src.Key, src.Generation})
	c.mu.Unlock()
}

type statCacheKey struct{}

func WithStatCache(ctx context.Context, c *StatCache) context.Context {
	if c == nil {
		return ctx
	}
	return context.WithValue(ctx, statCacheKey{}, c)
}

func statCacheFrom(ctx context.Context) *StatCache {
	c, _ := ctx.Value(statCacheKey{}).(*StatCache)
	return c
}
