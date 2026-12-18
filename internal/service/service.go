// Package service 是 CLI 和桌面共用的业务边界。
package service

import (
	"context"
	"errors"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/external"
	"github.com/realli07kkk/tokquill/internal/ingest"
	"github.com/realli07kkk/tokquill/internal/storage"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const Version = "0.1.0-dev"

type dbFileStamp struct {
	valid    bool
	dbSize   int64
	dbModNs  int64
	hasWAL   bool
	walSize  int64
	walModNs int64
}

type runtimeState struct {
	dbMu       sync.RWMutex
	readDB     *storage.DB
	readDBInfo os.FileInfo

	projMu      sync.Mutex
	projEntries map[projCacheKey]projCacheEntry

	scanMu      sync.Mutex
	scanDBStamp dbFileStamp
	scanCaches  map[[2]string]*ingest.StatCache
}

type onInsertKey struct{}

// WithOnInsert 将扫描增量回调绑定到上下文，避免跨协程复制 Service 结构体。
func WithOnInsert(ctx context.Context, fn func(int64)) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, onInsertKey{}, fn)
}

func onInsertFrom(ctx context.Context, fallback func(int64)) func(int64) {
	if fn, ok := ctx.Value(onInsertKey{}).(func(int64)); ok && fn != nil {
		return fn
	}
	return fallback
}

type Service struct {
	Config   config.Store
	Registry agent.Registry
	Now      func() time.Time
	OnInsert func(int64)
	rt       *runtimeState
}

// EnableCache 启用桌面常驻模式的只读连接池、项目路径增量缓存和扫描文件状态缓存。调用方退出前须调用 Close。
func (s *Service) EnableCache() {
	if s.rt == nil {
		s.rt = &runtimeState{
			projEntries: make(map[projCacheKey]projCacheEntry),
			scanCaches:  make(map[[2]string]*ingest.StatCache),
			scanDBStamp: currentDBStamp(s.Config.Work),
		}
	}
}

// 授权范围发生变化时及时释放该来源的路径和文件缓存，即使最后一个来源被停用也无需等待下次扫描。
func (s *Service) forgetAgent(id string) {
	if s.rt == nil {
		return
	}
	s.rt.scanMu.Lock()
	for k := range s.rt.scanCaches {
		if k[0] == id {
			delete(s.rt.scanCaches, k)
		}
	}
	s.rt.scanMu.Unlock()
	s.rt.projMu.Lock()
	for k := range s.rt.projEntries {
		if k.agentID == id {
			delete(s.rt.projEntries, k)
		}
	}
	if len(s.rt.projEntries) == 0 {
		s.rt.projEntries = make(map[projCacheKey]projCacheEntry)
	}
	s.rt.projMu.Unlock()
}

// Close 释放常驻只读数据库连接并清空内存缓存。
func (s *Service) Close() {
	if s == nil || s.rt == nil {
		return
	}
	s.rt.dbMu.Lock()
	if s.rt.readDB != nil {
		s.rt.readDB.Close()
		s.rt.readDB = nil
		s.rt.readDBInfo = nil
	}
	s.rt.dbMu.Unlock()
	s.rt.projMu.Lock()
	clear(s.rt.projEntries)
	s.rt.projMu.Unlock()
	s.rt.scanMu.Lock()
	clear(s.rt.scanCaches)
	s.rt.scanDBStamp = dbFileStamp{}
	s.rt.scanMu.Unlock()
}

func (s *Service) openRead(ctx context.Context) (*storage.DB, func(), error) {
	if s.rt == nil {
		d, e := storage.Open(ctx, s.Config.Work, false)
		if errors.Is(e, os.ErrNotExist) {
			return nil, func() {}, nil
		}
		if e != nil {
			return nil, func() {}, e
		}
		return d, d.Close, nil
	}
	path := filepath.Join(s.Config.Work, "usage.db")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		s.rt.dbMu.Lock()
		if s.rt.readDB != nil {
			s.rt.readDB.Close()
			s.rt.readDB = nil
			s.rt.readDBInfo = nil
		}
		s.rt.dbMu.Unlock()
		return nil, func() {}, nil
	}
	if err != nil {
		return nil, func() {}, core.Storage
	}
	s.rt.dbMu.RLock()
	if s.rt.readDB != nil && s.rt.readDBInfo != nil && os.SameFile(st, s.rt.readDBInfo) {
		return s.rt.readDB, s.rt.dbMu.RUnlock, nil
	}
	s.rt.dbMu.RUnlock()

	s.rt.dbMu.Lock()
	if s.rt.readDB != nil && s.rt.readDBInfo != nil && os.SameFile(st, s.rt.readDBInfo) {
		s.rt.dbMu.Unlock()
		s.rt.dbMu.RLock()
		if s.rt.readDB != nil {
			return s.rt.readDB, s.rt.dbMu.RUnlock, nil
		}
		s.rt.dbMu.RUnlock()
		return s.openRead(ctx)
	}
	if s.rt.readDB != nil {
		s.rt.readDB.Close()
		s.rt.readDB = nil
		s.rt.readDBInfo = nil
	}
	d, e := storage.Open(ctx, s.Config.Work, false)
	if e != nil {
		s.rt.dbMu.Unlock()
		if errors.Is(e, os.ErrNotExist) {
			return nil, func() {}, nil
		}
		return nil, func() {}, e
	}
	s.rt.readDB = d
	s.rt.readDBInfo = st
	s.rt.dbMu.Unlock()

	s.rt.dbMu.RLock()
	if s.rt.readDB != d {
		s.rt.dbMu.RUnlock()
		return s.openRead(ctx)
	}
	return d, s.rt.dbMu.RUnlock, nil
}

type Request struct {
	Op          string         `json:"operation"`
	Filter      storage.Filter `json:"filter"`
	ID          string         `json:"agent_id"`
	Path        string         `json:"path"`
	Paths       []string       `json:"roots"`
	Root        string         `json:"root_id"`
	AllowShared bool           `json:"allow_shared_root"`
	Replay      bool           `json:"replay"`
	Fingerprint string         `json:"fingerprint"`
	Digest      string         `json:"digest"`
	Interval    int            `json:"interval"`
}
type Agent struct {
	ID         string `json:"agent_id"`
	Name       string `json:"name"`
	Origin     string `json:"origin"`
	Version    string `json:"version"`
	Trusted    bool   `json:"trusted"`
	Enabled    bool   `json:"enabled"`
	Authorized bool   `json:"authorized"`
	Roots      int    `json:"roots"`
	Issue      string `json:"issue"`
}
type Status struct {
	storage.State
	Version  string  `json:"version"`
	Protocol int     `json:"protocol"`
	DB       int     `json:"db_version"`
	Coverage string  `json:"coverage"`
	Agents   []Agent `json:"agents"`
	Bytes    int64   `json:"database_bytes"`
	WAL      int64   `json:"wal_bytes"`
	Interval int     `json:"scan_interval_seconds"`
	Digest   string  `json:"digest"`
}

func (s *Service) adapter(id string, t config.Trust) (agent.Adapter, error) {
	if a := s.Registry.Get(id).Adapter; a != nil {
		return a, nil
	}
	return external.Installed(s.Config.Host, id, t.Installed[id])
}

func (s *Service) scanAdapter(id string, t config.Trust) (agent.Adapter, error) {
	if a := s.Registry.Get(id).Adapter; a != nil {
		return a, nil
	}
	return external.Prepared(s.Config.Host, id, t.Installed[id])
}

// coverage 仅读取配置、信任与 scan_status，避免概览查询触发全量 event_ids 墓碑统计。
func (s *Service) coverage(ctx context.Context, d *storage.DB) (string, error) {
	c, e := s.Config.Load()
	if e != nil {
		return "", e
	}
	t, e := s.Config.Trust()
	if e != nil {
		return "", e
	}
	scans, e := d.Scans(ctx)
	if e != nil {
		return "", e
	}
	last := make(map[[2]string]storage.Scan, len(scans))
	for _, scan := range scans {
		last[[2]string{scan.ID, scan.Root}] = scan
	}
	cov := "none"
	for id, cfg := range c.Agents {
		if !cfg.Enabled {
			continue
		}
		if cov == "none" {
			cov = "complete"
		}
		trusted := s.Registry.Get(id).Adapter != nil
		if !trusted {
			if fp := t.Installed[id]; fp != "" {
				_, trusted = external.Metadata(s.Config.Host, id, fp)
			}
		}
		if !trusted || !s.Config.Allowed(t, id, cfg) {
			return "partial", nil
		}
		for _, r := range cfg.Roots {
			if last[[2]string{id, r.ID}].Result != "success" {
				return "partial", nil
			}
		}
	}
	return cov, nil
}
func (s *Service) status(ctx context.Context, d *storage.DB) (Status, error) {
	st := Status{Version: Version, Protocol: 1, Coverage: "none", Agents: []Agent{}}
	c, e := s.Config.Load()
	if e != nil {
		return st, e
	}
	t, e := s.Config.Trust()
	if e != nil {
		return st, e
	}
	st.Interval = c.Interval
	st.Digest = c.Digest
	if d != nil {
		st.DB = 1
	}
	st.State, e = d.State(ctx)
	if e != nil {
		return st, e
	}
	for suffix, size := range map[string]*int64{"": &st.Bytes, "-wal": &st.WAL} {
		if info, e := os.Stat(filepath.Join(s.Config.Work, "usage.db"+suffix)); e == nil {
			*size = info.Size()
		}
	}
	ids := map[string]bool{}
	for id := range s.Registry.IDs() {
		ids[id] = true
	}
	for id := range c.Agents {
		ids[id] = true
	}
	for id := range t.Installed {
		ids[id] = true
	}
	last := make(map[[2]string]storage.Scan, len(st.Scans))
	for _, scan := range st.Scans {
		ids[scan.ID] = true
		last[[2]string{scan.ID, scan.Root}] = scan
	}
	for id := range ids {
		cfg := c.Agents[id]
		origin, _, _ := strings.Cut(id, ".")
		a := Agent{ID: id, Name: id, Origin: origin, Enabled: cfg.Enabled, Roots: len(cfg.Roots), Authorized: s.Config.Allowed(t, id, cfg)}
		if b := s.Registry.Get(id); b.Adapter != nil {
			a.Trusted = true
			a.Version = b.Adapter.Descriptor().Version
			a.Name = b.Name
		} else if fp := t.Installed[id]; fp != "" {
			if m, ok := external.Metadata(s.Config.Host, id, fp); ok {
				a.Name = m.Name
				a.Version = m.Version
				a.Trusted = true
			} else {
				a.Issue = "UNTRUSTED_PLUGIN"
			}
		} else {
			a.Issue = "MISSING_AGENT"
		}
		if a.Enabled {
			if st.Coverage == "none" {
				st.Coverage = "complete"
			}
			if !a.Authorized || !a.Trusted {
				st.Coverage = "partial"
				if a.Issue == "" {
					a.Issue = "APPROVAL_REQUIRED"
				}
			}
			for _, r := range cfg.Roots {
				prev := last[[2]string{id, r.ID}]
				if prev.Result != "success" {
					st.Coverage = "partial"
					if a.Issue == "" {
						a.Issue = prev.Issue
					}
				}
			}
		}
		st.Agents = append(st.Agents, a)
	}
	slices.SortFunc(st.Agents, func(x, y Agent) int { return strings.Compare(x.ID, y.ID) })
	return st, nil
}
func (s *Service) Do(ctx context.Context, r Request) (result any, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = core.Internal
		}
	}()
	if r.ID != "" && !core.AgentID(r.ID) {
		return nil, core.Invalid
	}
	switch r.Op {
	case "inspect":
		p, e := external.Inspect(r.Path)
		if e != nil {
			return nil, e
		}
		return p, nil
	case "trust":
		p, e := external.Install(s.Config.Host, r.Path, r.Fingerprint)
		if e != nil {
			return nil, e
		}
		if e = s.Config.Register(p.ID, p.Fingerprint); e != nil {
			return nil, e
		}
		return p, nil
	case "revoke":
		if e := s.Config.Register(r.ID, ""); e != nil {
			return nil, e
		}
		s.forgetAgent(r.ID)
		return nil, nil
	case "settings":
		return s.settings()
	case "projects":
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return s.projects(ctx)
	case "enable", "enable-default", "disable":
		if r.ID == "" || r.Op == "enable" && len(r.Paths) == 0 || r.Op == "enable-default" && len(r.Paths) != 0 {
			return nil, core.Invalid
		}
		t, e := s.Config.Trust()
		if e != nil {
			return nil, e
		}
		if r.Op == "disable" {
			r.Paths = nil
		} else {
			if r.Fingerprint != "" && r.Fingerprint != t.Installed[r.ID] {
				return nil, core.Untrusted
			}
			if _, e = s.adapter(r.ID, t); e != nil {
				return nil, e
			}
			if r.Op == "enable-default" {
				root := s.defaultDirectory(r.ID, t)
				if root == "" {
					return nil, core.Code("NO_DEFAULT_DIR")
				}
				r.Paths = []string{root}
			}
		}
		if e = s.Config.UpdateRoots(r.ID, t.Installed[r.ID], r.Paths, r.Digest, r.AllowShared); e != nil {
			return nil, e
		}
		s.forgetAgent(r.ID)
		return map[string]any{"agent_id": r.ID, "enabled": r.Op != "disable"}, nil
	case "interval":
		return nil, s.Config.Interval(r.Digest, r.Interval)
	case "rescan":
		return s.scan(ctx, r)
	case "status", "agents", "plugins", "overview", "recent", "dashboard":
	default:
		return nil, core.Invalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	d, release, e := s.openRead(ctx)
	if e != nil {
		return nil, e
	}
	defer release()
	f := r.Filter
	now := s.Now().UnixMilli()
	if f.From == "" {
		f.From = storage.Date(now / core.Day)
		if r.Op == "recent" {
			f.From = storage.Date(now/core.Day - 29)
		}
	}
	if f.To == "" {
		f.To = storage.Date(now/core.Day + 1)
	}
	if r.Op == "recent" {
		if f.Limit == 0 {
			f.Limit = 50
		}
		return d.Recent(ctx, f, now)
	}
	if r.Op == "overview" || r.Op == "dashboard" {
		cov, e := s.coverage(ctx, d)
		if e != nil {
			return nil, e
		}
		if r.Op == "dashboard" {
			results, e := d.Dashboard(ctx, f)
			if e != nil {
				return nil, e
			}
			for k, o := range results {
				o.Coverage = cov
				results[k] = o
			}
			return results, nil
		}
		o, e := d.Overview(ctx, f)
		o.Coverage = cov
		return o, e
	}
	st, e := s.status(ctx, d)
	if e != nil {
		return nil, e
	}
	switch r.Op {
	case "status":
		return st, nil
	case "agents":
		return st.Agents, nil
	default:
		return slices.DeleteFunc(st.Agents, func(a Agent) bool { return a.Origin != "custom" }), nil
	}
}
