package storage

import (
	"testing"

	"github.com/realli07kkk/tokquill/internal/core"
)

func TestArchiveIfNeededTombstoneCacheAndPruneCheckpoints(t *testing.T) {
	ctx := t.Context()
	d, err := Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	desc := core.Descriptor{ID: "builtin.cache", Version: "1", Identity: 1, State: 1}
	srcA := core.Source{Key: core.Key("a.jsonl"), Generation: core.Key("g1"), Role: "usage"}
	srcB := core.Source{Key: core.Key("b.jsonl"), Generation: core.Key("g2"), Role: "usage"}

	const day0 = int64(20000) * core.Day
	const day40 = int64(20040) * core.Day

	// 首次扫描写入两条不同来源的游标和一条超过 30 天的旧事件
	s, err := d.Start(ctx, desc, "root", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(srcA); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(core.Batch{
		Checkpoint: core.Checkpoint{Rev: 0, Cursor: &core.Cursor{Position: "10", State: []string{}}},
		Events:     []core.Event{{Key: core.Key("old"), At: day0, Output: core.Ptr(int64(5))}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.End(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(srcB); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(core.Batch{
		Checkpoint: core.Checkpoint{Rev: 0, Cursor: &core.Cursor{Position: "20", State: []string{}}},
		Events:     []core.Event{{Key: core.Key("recent"), At: day40, Output: core.Ptr(int64(7))}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.End(); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish("success", ""); err != nil {
		t.Fatal(err)
	}

	// 验证轻量 Scans 接口不触发墓碑统计且返回正确状态
	scans, err := d.Scans(ctx)
	if err != nil || len(scans) != 1 || scans[0].Result != "success" {
		t.Fatalf("scans=%+v err=%v", scans, err)
	}

	// 首次归档应归档 old 事件
	c1, err := d.ArchiveIfNeeded(ctx, day40)
	if err != nil || c1.Archived != 1 {
		t.Fatalf("first archive=%+v err=%v", c1, err)
	}
	st1, err := d.State(ctx)
	if err != nil || st1.Tombstones != 1 {
		t.Fatalf("state1=%+v err=%v", st1, err)
	}

	// 无新增旧事件时 ArchiveIfNeeded 应直接复用已有 cleanup 记录而不开启写事务
	c2, err := d.ArchiveIfNeeded(ctx, day40+60_000)
	if err != nil || c2.At != c1.At || c2.Archived != c1.Archived {
		t.Fatalf("expected noop archive, got %+v vs %+v (err=%v)", c2, c1, err)
	}
	st2, err := d.State(ctx)
	if err != nil || st2.Tombstones != 1 {
		t.Fatalf("cached state=%+v err=%v", st2, err)
	}

	// 模拟 srcA 已删除、srcB 走内存快速路径 Touch，清理后应只删除 srcA 的陈旧游标
	s2, err := d.Start(ctx, desc, "root", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	s2.Touch(srcB)
	if err := s2.PruneStaleCheckpoints(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s2.Finish("success", ""); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.read.QueryRowContext(ctx, "SELECT count(*) FROM source_checkpoints").Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected 1 remaining checkpoint, got %d (err=%v)", count, err)
	}
}
