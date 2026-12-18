//go:build performance

package storage

import (
	"database/sql"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/realli07kkk/tokquill/internal/core"
	"modernc.org/sqlite"
)

// 只在隔离的测试连接上读计数器。每次读取后清零，不改生产驱动或缓存大小。
func pageCounter(t *testing.T, db *sql.DB, op sqlite.DBStatusOp) int {
	t.Helper()
	c, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var n int
	err = c.Raw(func(raw any) error {
		var e error
		n, _, e = raw.(sqlite.DBStatus).Status(op, true)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPerformanceStorage(t *testing.T) {
	d := database(t)
	d.read.SetMaxOpenConns(1)
	s := session(t, d, false)
	ctx := t.Context()
	d.Checkpoint(ctx)
	pageCounter(t, d.write, sqlite.DBStatusCacheWrite)
	// 复用写入样本做冷、热读取，避免每轮查询重新造库。
	const total = 8192
	const base = 20000*core.Day + 8*3600000
	checkpoints := 0
	for i := range total / 256 {
		events := make([]core.Event, 256)
		for j := range events {
			k := i*256 + j
			events[j] = core.Event{
				Key:     core.Key("event", strconv.Itoa(k)),
				At:      base - int64(k)*(29*core.Day)/total,
				Project: core.Ptr(core.Key("project", strconv.Itoa(k%113))), Model: core.Ptr("model-" + strconv.Itoa(k%7)),
				Input: core.Ptr(int64(10)), Read: core.Ptr(int64(70)), Write: core.Ptr(int64(20)),
				InputTotal: core.Ptr(int64(100)), Output: core.Ptr(int64(12)),
			}
		}
		if _, err := s.Commit(batch(int64(i), events...)); err != nil {
			t.Fatal(err)
		}
		var busy, frames, done int
		if err := d.write.QueryRow("PRAGMA wal_checkpoint(NOOP)").Scan(&busy, &frames, &done); err != nil || busy != 0 || frames <= 0 {
			t.Fatal("不能读取 WAL 计数", err)
		}
		if done > 0 {
			checkpoints++
		}
	}
	if s.Inserted != total || s.Duplicates != 0 || checkpoints == 0 {
		t.Fatal("写入或自动检查点计数异常")
	}
	t.Logf("PERF cache_writes %d", pageCounter(t, d.write, sqlite.DBStatusCacheWrite))
	t.Logf("PERF checkpoint_batches %d", checkpoints)
	d.Checkpoint(ctx)
	if _, err := d.read.Exec("PRAGMA shrink_memory"); err != nil {
		t.Fatal(err)
	}
	f := Filter{From: Date(19636), To: Date(20001), Group: "history", TZOffset: 480}
	read := func() {
		rows, err := d.Dashboard(ctx, f)
		if err != nil || rows["day"].N != total || len(rows["project"].Groups) != 113 || len(rows["model"].Groups) != 7 || *rows["day"].Metrics["total"].Sum != total*112 {
			t.Fatal("历史统计对账失败", err)
		}
	}
	pageCounter(t, d.read, sqlite.DBStatusCacheHit)
	pageCounter(t, d.read, sqlite.DBStatusCacheMiss)
	read()
	hits := pageCounter(t, d.read, sqlite.DBStatusCacheHit)
	misses := pageCounter(t, d.read, sqlite.DBStatusCacheMiss)
	t.Logf("PERF page_lookups %d", hits+misses)
	t.Logf("PERF cache_misses %d", misses)
	for range 25 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		read()
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		t.Logf("PERF history_ms %.3f", float64(elapsed)/1e6)
		t.Logf("PERF history_bytes %d", after.TotalAlloc-before.TotalAlloc)
	}
}
