// Package service 是 CLI 和桌面共用的业务边界。
package service

import (
	"context"
	"errors"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/external"
	"github.com/realli07kkk/tokquill/internal/storage"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const Version = "0.1.0-dev"

type Service struct {
	Config   config.Store
	Registry agent.Registry
	Now      func() time.Time
	OnInsert func(int64)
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
	last := map[string]storage.Scan{}
	for _, scan := range st.Scans {
		ids[scan.ID] = true
		last[scan.ID+scan.Root] = scan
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
				prev := last[id+r.ID]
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
		return nil, s.Config.Register(r.ID, "")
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
		return map[string]any{"agent_id": r.ID, "enabled": r.Op != "disable"}, nil
	case "interval":
		return nil, s.Config.Interval(r.Digest, r.Interval)
	case "rescan":
		return s.scan(ctx, r)
	case "status", "agents", "plugins", "overview", "recent":
	default:
		return nil, core.Invalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	d, e := storage.Open(ctx, s.Config.Work, false)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return nil, e
	}
	if d != nil {
		defer d.Close()
	}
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
	st, e := s.status(ctx, d)
	if e != nil {
		return nil, e
	}
	switch r.Op {
	case "status":
		return st, nil
	case "agents":
		return st.Agents, nil
	case "plugins":
		return slices.DeleteFunc(st.Agents, func(a Agent) bool { return a.Origin != "custom" }), nil
	default:
		o, e := d.Overview(ctx, f)
		o.Coverage = st.Coverage
		return o, e
	}
}
