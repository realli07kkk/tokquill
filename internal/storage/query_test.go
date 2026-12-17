package storage

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"testing"
)

func TestRead(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	v := core.Event{Key: core.Key("1"), At: core.Day, Output: core.Ptr(int64(7)), Read: core.Ptr(int64(0)), Model: core.Ptr("test")}
	w := v
	w.Key = core.Key("2")
	w.InputTotal = core.Ptr(int64(3))
	x := v
	x.Key = core.Key("3")
	x.At = 0
	x.Model = nil
	if _, e := s.Commit(batch(0, v, w, x)); e != nil {
		t.Fatal(e)
	}
	if e := s.Finish("success", ""); e != nil {
		t.Fatal(e)
	}
	f := Filter{From: Date(0), To: Date(3), Limit: 1}
	for i := range 2 {
		for _, g := range []string{"", "day", "agent", "project", "model"} {
			f.Group = g
			o, e := d.Overview(t.Context(), f)
			if e != nil || o.N != 3 || *o.Metrics["output"].Sum != 21 || o.Metrics["total"].Quality != "Partial" || o.Metrics["input"].Sum != nil {
				t.Fatal(e, o)
			}
			if g == "model" && len(o.Groups) != 2 {
				t.Fatal(o)
			}
		}
		if i == 0 {
			if _, e := d.Archive(t.Context(), 30*core.Day); e != nil {
				t.Fatal(e)
			}
		}
	}
	st, e := d.State(t.Context())
	if e != nil || st.Tombstones != 1 || st.Scans[0].Inserted != 3 {
		t.Fatal(e, st)
	}
	p, e := d.Recent(t.Context(), f, 30*core.Day)
	if e != nil || !p.Truncated || p.Next == "" {
		t.Fatal(p, e)
	}
	f.Cursor = p.Next
	next, e := d.Recent(t.Context(), f, 30*core.Day)
	if e != nil || next.Next != "" || len(next.Rows) != 1 || (p.Rows[0].Total == nil) == (next.Rows[0].Total == nil) {
		t.Fatal(next, e)
	}
	f.Model = "~"
	if _, e = d.Recent(t.Context(), f, 30*core.Day); e == nil {
		t.Fatal("cursor reused")
	}
	if o, e := d.Overview(t.Context(), f); e != nil || o.N != 1 {
		t.Fatal(o, e)
	}
}

func TestLocalTimezoneOffset(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	// 2026-01-01 18:00:00 UTC = 2026-01-02 02:00:00 UTC+8
	atUTC := int64(20454)*core.Day + 18*3600*1000
	ev := core.Event{
		Key: core.Key("tz1"), At: atUTC,
		Input: core.Ptr(int64(10)), Read: core.Ptr(int64(0)), Write: core.Ptr(int64(0)), Output: core.Ptr(int64(5)),
		Model: core.Ptr("tz-model"),
	}
	if _, e := s.Commit(batch(0, ev)); e != nil {
		t.Fatal(e)
	}
	if e := s.Finish("success", ""); e != nil {
		t.Fatal(e)
	}
	utcDay := Date(20454)
	nextDay := Date(20455)
	dayAfter := Date(20456)

	// UTC 下归入 2026-01-01
	oUTC, e := d.Overview(t.Context(), Filter{From: utcDay, To: dayAfter, Group: "day"})
	if e != nil || len(oUTC.Groups) != 1 || *oUTC.Groups[0].Key != utcDay {
		t.Fatal(oUTC, e)
	}
	// UTC+8 下归入 2026-01-02
	oLocal, e := d.Overview(t.Context(), Filter{From: nextDay, To: dayAfter, Group: "day", TZOffset: 480})
	if e != nil || oLocal.N != 1 || len(oLocal.Groups) != 1 || *oLocal.Groups[0].Key != nextDay {
		t.Fatal(oLocal, e)
	}
	// Recent 同样按本地日界筛选
	pLocal, e := d.Recent(t.Context(), Filter{From: nextDay, To: dayAfter, Limit: 10, TZOffset: 480}, atUTC)
	if e != nil || len(pLocal.Rows) != 1 || pLocal.Rows[0].At != atUTC {
		t.Fatal(pLocal, e)
	}
	pMiss, e := d.Recent(t.Context(), Filter{From: utcDay, To: nextDay, Limit: 10, TZOffset: 480}, atUTC)
	if e != nil || len(pMiss.Rows) != 0 {
		t.Fatal(pMiss, e)
	}
	// 非法偏移拒绝
	if _, e := d.Overview(t.Context(), Filter{From: utcDay, To: nextDay, TZOffset: 900}); e != core.Invalid {
		t.Fatalf("want INVALID_ARGUMENT, got %v", e)
	}
}

func TestHourlyOverview(t *testing.T) {
	d := database(t)
	s := session(t, d, false)
	dayBase := int64(20454) * core.Day // 2026-01-01 00:00:00 UTC
	ev := func(name string, at int64, out int64) core.Event {
		return core.Event{
			Key: core.Key(name), At: at,
			Input: core.Ptr(int64(100)), Read: core.Ptr(int64(0)), Write: core.Ptr(int64(0)), Output: core.Ptr(out),
			Model: core.Ptr("hour-model"),
		}
	}
	// 同日 UTC 02:15 与 02:45 合并为 02 时；UTC 18:30 在 UTC+8 下归入次日 02 时；另加一条早期事件用于测试归档空键。
	events := []core.Event{
		ev("h1", dayBase+2*3600*1000+15*60*1000, 10),
		ev("h2", dayBase+2*3600*1000+45*60*1000, 20),
		ev("h3", dayBase+18*3600*1000+30*60*1000, 30),
		ev("old", 1000, 5),
	}
	if _, e := s.Commit(batch(0, events...)); e != nil {
		t.Fatal(e)
	}
	if e := s.Finish("success", ""); e != nil {
		t.Fatal(e)
	}

	// UTC 视角 2026-01-01：02 时 (2 条, output=30) 与 18 时 (1 条, output=30)
	oUTC, e := d.Overview(t.Context(), Filter{From: "2026-01-01", To: "2026-01-02", Group: "hour"})
	if e != nil || oUTC.N != 3 || len(oUTC.Groups) != 2 {
		t.Fatalf("unexpected UTC hourly: %+v err=%v", oUTC, e)
	}
	if *oUTC.Groups[0].Key != "2026-01-01 02" || oUTC.Groups[0].N != 2 || *oUTC.Groups[0].Metrics["output"].Sum != 30 {
		t.Fatalf("unexpected first UTC hour: %+v", oUTC.Groups[0])
	}
	if *oUTC.Groups[1].Key != "2026-01-01 18" || oUTC.Groups[1].N != 1 || *oUTC.Groups[1].Metrics["output"].Sum != 30 {
		t.Fatalf("unexpected second UTC hour: %+v", oUTC.Groups[1])
	}

	// UTC+8 视角 2026-01-01：02:15/02:45 UTC -> 10:15/10:45 本地，18:30 UTC 已跨入次日
	oPlus8Day1, e := d.Overview(t.Context(), Filter{From: "2026-01-01", To: "2026-01-02", Group: "hour", TZOffset: 480})
	if e != nil || oPlus8Day1.N != 2 || len(oPlus8Day1.Groups) != 1 || *oPlus8Day1.Groups[0].Key != "2026-01-01 10" {
		t.Fatalf("unexpected UTC+8 day1: %+v err=%v", oPlus8Day1, e)
	}
	// UTC+8 视角 2026-01-02：18:30 UTC -> 2026-01-02 02 时
	oPlus8Day2, e := d.Overview(t.Context(), Filter{From: "2026-01-02", To: "2026-01-03", Group: "hour", TZOffset: 480})
	if e != nil || oPlus8Day2.N != 1 || len(oPlus8Day2.Groups) != 1 || *oPlus8Day2.Groups[0].Key != "2026-01-02 02" {
		t.Fatalf("unexpected UTC+8 day2: %+v err=%v", oPlus8Day2, e)
	}

	// UTC+5:30 视角：18:30 UTC -> 2026-01-02 00:00 本地
	oHalf, e := d.Overview(t.Context(), Filter{From: "2026-01-02", To: "2026-01-03", Group: "hour", TZOffset: 330})
	if e != nil || oHalf.N != 1 || len(oHalf.Groups) != 1 || *oHalf.Groups[0].Key != "2026-01-02 00" {
		t.Fatalf("unexpected UTC+5:30: %+v err=%v", oHalf, e)
	}

	// 负偏移靠近 1970 起点：1970-01-01 00:00:01 UTC 在 UTC-5 为 1969-12-31 19 时
	oNeg, e := d.Overview(t.Context(), Filter{From: "1969-12-31", To: "1970-01-01", Group: "hour", TZOffset: -300})
	if e != nil || oNeg.N != 1 || len(oNeg.Groups) != 1 || *oNeg.Groups[0].Key != "1969-12-31 19" {
		t.Fatalf("unexpected UTC-5 epoch: %+v err=%v", oNeg, e)
	}

	// 归档 1970-01-01 后按小时查询：总量保留且归档行以空键返回，不伪造小时
	if _, e := d.Archive(t.Context(), 30*core.Day); e != nil {
		t.Fatal(e)
	}
	oArch, e := d.Overview(t.Context(), Filter{From: "1970-01-01", To: "1970-01-02", Group: "hour"})
	if e != nil || oArch.N != 1 || len(oArch.Groups) != 1 || oArch.Groups[0].Key != nil || *oArch.Metrics["output"].Sum != 5 {
		t.Fatalf("unexpected archived hourly: %+v err=%v", oArch, e)
	}
}
