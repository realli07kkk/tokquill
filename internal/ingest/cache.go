package ingest

import (
	"context"
	"encoding/hex"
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

// 每个根目录限制内存占用。淘汰或未缓存的文件始终回到持久游标校验。
const maxCachedSources = 32768

type stampKey [64]byte
type stampEntry struct {
	stamp FileStamp
	seen  uint64
}

func sourceStampKey(src core.Source) (key stampKey, ok bool) {
	if len(src.Key) != 64 || len(src.Generation) != 64 {
		return key, false
	}
	_, e := hex.Decode(key[:32], []byte(src.Key))
	_, g := hex.Decode(key[32:], []byte(src.Generation))
	return key, e == nil && g == nil
}

// StatCache 每根同一时刻只有一次扫描，跨轮只保留最近完整扫描见到的文件。
type StatCache struct {
	mu                          sync.Mutex
	entries                     map[stampKey]stampEntry
	round                       uint64
	hits                        int
	complete, changed, overflow bool
}

func NewStatCache() *StatCache {
	return &StatCache{entries: make(map[stampKey]stampEntry), round: 1}
}

// FinishScan 只在前后两轮都完整、所有缓存均命中且没有新增/淘汰时允许跳过清理。
func (c *StatCache) FinishScan(success bool, seen int) (unchanged bool) {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	unchanged = success && c.complete && !c.changed && !c.overflow && c.hits == len(c.entries) && seen == c.hits
	if !success {
		c.entries = make(map[stampKey]stampEntry)
	} else if !unchanged {
		oldSize := len(c.entries)
		for k, entry := range c.entries {
			if entry.seen != c.round {
				delete(c.entries, k)
			}
		}
		if oldSize > 1024 && len(c.entries) < oldSize/4 {
			entries := make(map[stampKey]stampEntry, len(c.entries))
			for k, e := range c.entries {
				entries[k] = e
			}
			c.entries = entries
		}
	}
	c.complete = success && !c.overflow && seen == len(c.entries)
	c.changed = false
	c.overflow = false
	c.hits = 0
	c.round++
	return unchanged
}

// Match 仅对修改时间距今超过 2 秒的静止文件启用快速跳过。
func (c *StatCache) Match(src core.Source, stamp FileStamp, now time.Time) bool {
	if c == nil {
		return false
	}
	cutoff := now.Add(-2 * time.Second).UnixNano()
	if stamp.ModTimeNs > cutoff || stamp.HasWAL && stamp.WALModTimeNs > cutoff {
		return false
	}
	key, valid := sourceStampKey(src)
	if !valid {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	prev, ok := c.entries[key]
	if !ok || prev.stamp != stamp {
		return false
	}
	if prev.seen != c.round {
		prev.seen = c.round
		c.entries[key] = prev
		c.hits++
	}
	return true
}

func (c *StatCache) Record(src core.Source, stamp FileStamp) {
	if c == nil {
		return
	}
	key, ok := sourceStampKey(src)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changed = true
	if _, exists := c.entries[key]; !ok || !exists && len(c.entries) >= maxCachedSources {
		c.overflow = true
		return
	}
	c.entries[key] = stampEntry{stamp, c.round}
}

func (c *StatCache) Delete(src core.Source) {
	if c == nil {
		return
	}
	key, ok := sourceStampKey(src)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.overflow = true
	if ok {
		delete(c.entries, key)
	}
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
