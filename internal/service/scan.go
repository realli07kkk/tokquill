package service

import (
	"context"
	"errors"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"github.com/realli07kkk/tokquill/internal/storage"
	"slices"
	"strings"
	"time"
)

type Result struct {
	ID     string `json:"agent_id"`
	Root   string `json:"root_id"`
	Result string `json:"result"`
	MS     int64  `json:"elapsed_ms"`
	storage.Counts
}
type Report struct {
	Results []Result        `json:"results"`
	Cleanup storage.Cleanup `json:"cleanup"`
}

func Code(e error) core.Code {
	var c core.Code
	if errors.As(e, &c) {
		return c
	}
	if errors.Is(e, context.Canceled) {
		return "CANCELLED"
	}
	return core.Internal
}
func Exit(e error) int {
	if e == nil {
		return 0
	}
	switch Code(e) {
	case core.Invalid, "INVALID_CURSOR":
		return 2
	case core.Config, core.Untrusted, core.Incompatible, "CONFIG_CHANGED", "NO_DEFAULT_DIR", "ROOT_OVERLAP", "INCOMPATIBLE_STATE":
		return 3
	case core.Busy, "LOCK_TIMEOUT":
		return 5
	case core.Storage, core.Stale, core.BindingConflict, core.Conflict, core.Overflow:
		return 6
	case core.Internal, "WORKER_STOPPED":
		return 1
	default:
		return 7
	}
}
func execute(ctx context.Context, a agent.Adapter, r core.Root, s *storage.Session) (err error) {
	defer func() {
		if recover() != nil {
			err = core.Code("ADAPTER_FAILED")
		}
	}()
	if err = a.Scan(ctx, r, s); (err == nil || err == core.Partial) && !s.Closed() {
		return core.Protocol
	}
	return err
}
func (s *Service) scan(ctx context.Context, r Request) (data any, retErr error) {
	if (r.Root != "" || r.Replay) && r.ID == "" {
		return nil, core.Invalid
	}
	l, e := platform.Lock(s.Config.Work, "scan")
	if e != nil {
		return nil, e
	}
	defer l.Close()
	begin := time.Now()
	stage := "scan"
	defer func() { rep, _ := data.(Report); record(s.Config.Work, begin, stage, retErr, rep) }()
	c, e := s.Config.Load()
	if e != nil {
		return nil, e
	}
	t, e := s.Config.Trust()
	if e != nil {
		return nil, e
	}
	type target struct {
		id   string
		root core.Root
	}
	var tasks []target
	for id, cfg := range c.Agents {
		if !cfg.Enabled || r.ID != "" && id != r.ID {
			continue
		}
		for _, root := range cfg.Roots {
			if r.Root == "" || root.ID == r.Root {
				tasks = append(tasks, target{id, root})
			}
		}
	}
	if len(tasks) == 0 && r.ID != "" {
		return nil, core.Invalid
	}
	slices.SortFunc(tasks, func(a, b target) int { return strings.Compare(a.id+"/"+a.root.ID, b.id+"/"+b.root.ID) })
	d, e := storage.Open(ctx, s.Config.Work, true)
	if e != nil {
		return nil, e
	}
	defer d.Close()
	if e = d.Interrupt(ctx); e != nil {
		return nil, e
	}
	rep := Report{Results: []Result{}}
	var outcome error
	for _, job := range tasks {
		if ctx.Err() != nil {
			return rep, core.Code("CANCELLED")
		}
		start := time.Now()
		id, root := job.id, job.root
		res := Result{ID: id, Root: root.ID, Result: "success"}
		guard := func() error { return s.Config.Check(id, t.Installed[id], root) }
		err := guard()
		var a agent.Adapter
		if err == nil {
			a, err = s.adapter(id, t)
		}
		var session *storage.Session
		if err == nil {
			session, err = d.Start(ctx, a.Descriptor(), root.ID, r.Replay, guard)
		}
		if err != nil && Exit(err) != 6 && ctx.Err() == nil {
			if e := d.Blocked(ctx, id, root.ID, string(Code(err))); e != nil {
				return rep, e
			}
		}
		if err == nil {
			session.OnInsert = s.OnInsert
			err = execute(ctx, a, root, session)
			res.Counts = session.Counts
			if err == nil && res.Issue != "" {
				res.Result = "partial"
				outcome = core.Partial
			}
		}
		if err != nil {
			res.Issue = string(Code(err))
			res.Result = "failed"
			if err == core.Partial {
				res.Result = "partial"
			}
			outcome = core.Partial
			if ctx.Err() != nil {
				res.Result = "cancelled"
			}
			if len(tasks) == 1 && Exit(err) == 3 {
				outcome = err
			}
		}
		res.MS = time.Since(start).Milliseconds()
		rep.Results = append(rep.Results, res)
		if session != nil && session.Finish(res.Result, res.Issue) != nil {
			return rep, core.Storage
		}
		if Exit(err) == 6 || Exit(err) == 5 {
			return rep, err
		}
	}
	if ctx.Err() != nil {
		return rep, core.Code("CANCELLED")
	}
	stage = "cleanup"
	rep.Cleanup, e = d.Archive(ctx, s.Now().UnixMilli())
	if e != nil {
		return rep, e
	}
	stage = "scan"
	return rep, outcome
}
