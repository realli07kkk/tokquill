package agent

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"testing"
)

type noop struct{ Adapter }

func (noop) Descriptor() core.Descriptor {
	return core.Descriptor{ID: "builtin.test", Version: "1", Identity: 1, State: 1}
}
func TestRegistry(t *testing.T) {
	r := Registry{}
	if r.Add(noop{}) != nil || r.Add(noop{}) == nil {
		t.Fatal("id collision")
	}
}
