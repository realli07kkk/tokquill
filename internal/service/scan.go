package service

import (
	"context"
	"errors"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
	"github.com/realli07kkk/tokquill/internal/platform"
	"github.com/realli07kkk/tokquill/internal/storage"
	"os"
	"path/filepath"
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
	// 仅通知桌面失效旧快照，不改变 CLI 响应。
	ExternalChange bool            `json:"-"`
	Results        []Result        `json:"results"`
	Cleanup        storage.Cleanup `json:"cleanup"`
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
func currentDBStamp(work string) dbFileStamp {
	var s dbFileStamp
	st, err := os.Lstat(filepath.Join(work, "usage.db"))
	if err != nil {
		return s
	}
	s.valid = true
	s.dbSize = st.Size()
	s.dbModNs = st.ModTime().UnixNano()
	if wst, err := os.Lstat(filepath.Join(work, "usage.db-wal")); err == nil && wst.Size() > 0 {
		s.hasWAL = true
		s.walSize = wst.Size()
		s.walModNs = wst.ModTime().UnixNano()
	}
	return s
}

func (s *Service) scanStatCache(id, rootID string, replay bool, prevIssue string) *ingest.StatCache {
	if s.rt == nil || s.Registry.Get(id).Adapter == nil {
		return nil
	}
	key := [2]string{id, rootID}
	s.rt.scanMu.Lock()
	defer s.rt.scanMu.Unlock()
	if replay || prevIssue != "" {
		delete(s.rt.scanCaches, key)
		if replay {
			return nil
		}
	}
	c := s.rt.scanCaches[key]
	if c == nil {
		c = ingest.NewStatCache()
		s.rt.scanCaches[key] = c
	}
	return c
}

type statTuple struct {
	exists bool
	size   int64
	modNs  int64
	mode   os.FileMode
}

func readStatTuple(path string) statTuple {
	st, err := os.Lstat(path)
	if err != nil {
		return statTuple{}
	}
	return statTuple{exists: true, size: st.Size(), modNs: st.ModTime().UnixNano(), mode: st.Mode()}
}

// cachedGuard 在单次扫描内按配置文件与目录元数据做轻量守卫，元数据未变时不重复解析 TOML/JSON 与 EvalSymlinks。
func (s *Service) cachedGuard(id, fp string, root core.Root) func() error {
	cfgPath := filepath.Join(s.Config.Work, "config.toml")
	trustPath := filepath.Join(s.Config.Host, "trust.json")
	var lastCfg, lastTrust, lastRoot statTuple
	var checkedAt time.Time
	valid := false
	return func() error {
		curCfg := readStatTuple(cfgPath)
		curTrust := readStatTuple(trustPath)
		curRoot := readStatTuple(root.Path)
		now := time.Now()
		if valid && curCfg == lastCfg && curTrust == lastTrust && curRoot == lastRoot && now.Sub(checkedAt) < 5*time.Second {
			return nil
		}
		if err := s.Config.Check(id, fp, root); err != nil {
			valid = false
			return err
		}
		lastCfg, lastTrust, lastRoot = curCfg, curTrust, curRoot
		checkedAt = now
		valid = true
		return nil
	}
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
	rep := Report{Results: []Result{}}
	if s.rt != nil {
		// 外部进程（例如独立 CLI）改动过数据库时，主动失效内存中的文件状态缓存。
		cur := currentDBStamp(s.Config.Work)
		s.rt.scanMu.Lock()
		if !s.rt.scanDBStamp.valid || cur != s.rt.scanDBStamp {
			rep.ExternalChange = s.rt.scanDBStamp.valid || cur.valid
			clear(s.rt.scanCaches)
		}
		s.rt.scanMu.Unlock()
		defer func() {
			s.rt.scanMu.Lock()
			s.rt.scanDBStamp = currentDBStamp(s.Config.Work)
			s.rt.scanMu.Unlock()
		}()
	}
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
	activeRoots := make(map[[2]string]bool)
	for id, cfg := range c.Agents {
		if !cfg.Enabled {
			continue
		}
		for _, root := range cfg.Roots {
			activeRoots[[2]string{id, root.ID}] = true
			if (r.ID == "" || id == r.ID) && (r.Root == "" || root.ID == r.Root) {
				tasks = append(tasks, target{id, root})
			}
		}
	}
	if s.rt != nil {
		s.rt.scanMu.Lock()
		for k := range s.rt.scanCaches {
			if !activeRoots[k] {
				delete(s.rt.scanCaches, k)
			}
		}
		s.rt.scanMu.Unlock()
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
	var outcome error
	onInsert := onInsertFrom(ctx, s.OnInsert)
	for _, job := range tasks {
		if ctx.Err() != nil {
			return rep, core.Code("CANCELLED")
		}
		start := time.Now()
		id, root := job.id, job.root
		res := Result{ID: id, Root: root.ID, Result: "success"}
		guard := s.cachedGuard(id, t.Installed[id], root)
		err := guard()
		var a agent.Adapter
		if err == nil {
			a, err = s.scanAdapter(id, t)
		}
		var session *storage.Session
		var cache *ingest.StatCache
		if err == nil {
			session, err = d.Start(ctx, a.Descriptor(), root.ID, r.Replay, guard)
		}
		if err != nil && Exit(err) != 6 && ctx.Err() == nil {
			if e := d.Blocked(ctx, id, root.ID, string(Code(err))); e != nil {
				return rep, e
			}
		}
		if err == nil {
			session.OnInsert = onInsert
			cache = s.scanStatCache(id, root.ID, r.Replay, session.Issue)
			scanCtx := ingest.WithStatCache(ctx, cache)
			err = execute(scanCtx, a, root, session)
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
		complete := session != nil && err == nil && res.Result == "success" && ctx.Err() == nil
		if !cache.FinishScan(complete, session.SeenSources()) && complete {
			if err := session.PruneStaleCheckpoints(ctx); err != nil {
				// 清理失败必须允许下一轮重试。
				cache.FinishScan(false, 0)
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
	rep.Cleanup, e = d.ArchiveIfNeeded(ctx, s.Now().UnixMilli())
	if e != nil {
		return rep, e
	}
	stage = "scan"
	return rep, outcome
}
