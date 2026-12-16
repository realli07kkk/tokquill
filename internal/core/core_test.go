package core

import "testing"

func n(i int64) *int64 { return &i }
func TestAmounts(t *testing.T) {
	a := Event{Key: Key("a"), InputTotal: n(100), Read: n(70), Output: n(12)}
	b := Event{Key: Key("b"), Input: n(10), Read: n(70), Write: n(20), Output: n(12)}
	c := Event{Key: Key("c"), Output: n(7)}
	for _, e := range []*Event{&a, &b, &c} {
		if ok, err := e.Normalize(); !ok || err != nil {
			t.Fatal(err)
		}
	}
	if a.Input != nil || a.Write != nil || *b.InputTotal != 100 || *a.InputTotal+*a.Output != 112 || c.InputTotal != nil {
		t.Fatal("incomplete input")
	}
	if Measure(*b.InputTotal+*b.Output, 1, 2).Quality != "Partial" || *Measure(*b.Output+*c.Output, 2, 2).Sum != 19 || Measure(0, 0, 0).Sum != nil || *Measure(0, 1, 1).Sum != 0 {
		t.Fatal("metrics")
	}
	for _, e := range []Event{{Input: n(-1)}, {Output: n(Max), InputTotal: n(1)}, {Input: n(3), InputTotal: n(2)}, {Input: n(1), Read: n(1), Write: n(1), InputTotal: n(4)}, {Model: Ptr("sk-sentinel")}} {
		e.Key = a.Key
		if _, err := e.Normalize(); err == nil {
			t.Fatal("accepted invalid event")
		}
	}
}
func TestBatch(t *testing.T) {
	b := Batch{Checkpoint: Checkpoint{Cursor: &Cursor{"1", []string{}}}, Events: []Event{{Key: Key("a")}}}
	if b.Normalize("latency", Checkpoint{}) == nil || b.Normalize("usage", Checkpoint{}) != nil || len(b.Events) != 0 || b.Diagnostics[0].Code != "PARTIAL_USAGE" {
		t.Fatal(b)
	}
	if b.Normalize("usage", b.Checkpoint) == nil {
		t.Fatal("stalled")
	}
}
