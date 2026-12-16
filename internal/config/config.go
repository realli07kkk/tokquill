package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/pelletier/go-toml/v2"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Agent struct {
	Enabled bool        `toml:"enabled" json:"enabled"`
	Roots   []core.Root `toml:"roots" json:"roots"`
}
type Settings struct {
	Version  int              `toml:"config_version" json:"config_version"`
	Interval int              `toml:"scan_interval_seconds" json:"scan_interval_seconds"`
	Agents   map[string]Agent `toml:"agents" json:"agents"`
	Digest   string           `toml:"-" json:"digest"`
}
type Trust struct {
	Installed map[string]string `json:"installed"`
	Grants    map[string]string `json:"grants"`
}
type Store struct{ Work, Host string }

func (s Store) Load() (Settings, error) {
	b, e := platform.Read(filepath.Join(s.Work, "config.toml"), 1<<20)
	c := Settings{Interval: 30, Agents: map[string]Agent{}, Digest: core.Hash(b)}
	if errors.Is(e, os.ErrNotExist) {
		c.Version = 1
		return c, nil
	}
	if e != nil || toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(&c) != nil || c.Version != 1 || c.Interval < 5 || c.Interval > 3600 {
		return Settings{}, core.Config
	}
	for id, a := range c.Agents {
		if !core.AgentID(id) || a.Enabled && len(a.Roots) == 0 {
			return Settings{}, core.Config
		}
		seen := map[string]bool{}
		for _, r := range a.Roots {
			if uuid.Validate(r.ID) != nil || seen[r.ID] || !filepath.IsAbs(r.Path) || platform.Remote(r.Path) || filepath.Clean(r.Path) != r.Path {
				return Settings{}, core.Config
			}
			seen[r.ID] = true
		}
	}
	return c, nil
}
func (s Store) Trust() (Trust, error) {
	b, e := platform.Read(filepath.Join(s.Host, "trust.json"), 4<<20)
	t := Trust{Installed: map[string]string{}, Grants: map[string]string{}}
	if errors.Is(e, os.ErrNotExist) {
		return t, nil
	}
	if e != nil || json.Unmarshal(b, &t) != nil || t.Installed == nil || t.Grants == nil {
		return Trust{}, core.Config
	}
	for id, f := range t.Installed {
		if !core.AgentID(id) || !strings.HasPrefix(id, "custom.") || !core.Digest(f) {
			return Trust{}, core.Config
		}
	}
	return t, nil
}
func (s Store) editTrust(fn func(Trust) error) error {
	l, e := platform.Lock(s.Host, "trust")
	if e != nil {
		return e
	}
	defer l.Close()
	t, e := s.Trust()
	if e != nil {
		return e
	}
	if e = fn(t); e != nil {
		return e
	}
	b, e := json.Marshal(t)
	if e != nil || len(b) > 4<<20 {
		return core.Config
	}
	return platform.Save(filepath.Join(s.Host, "trust.json"), b)
}
func (s Store) Register(id, fp string) error {
	if !strings.HasPrefix(id, "custom.") || !core.AgentID(id) || fp != "" && !core.Digest(fp) {
		return core.Invalid
	}
	return s.editTrust(func(t Trust) error {
		if t.Installed[id] != fp || fp == "" {
			for k := range t.Grants {
				if strings.HasPrefix(k, id+"/") {
					delete(t.Grants, k)
				}
			}
		}
		if fp == "" {
			delete(t.Installed, id)
		} else {
			t.Installed[id] = fp
		}
		return nil
	})
}
func (s Store) scope(id string) string { return id + "/" + core.Key(s.Work) }
func grant(fp string, a Agent) string  { b, _ := json.Marshal(a); return core.Key(fp, string(b)) }
func (s Store) Allowed(t Trust, id string, a Agent) bool {
	fp := t.Installed[id]
	return a.Enabled && (!strings.HasPrefix(id, "custom.") || fp != "") && t.Grants[s.scope(id)] == grant(fp, a)
}
func (s Store) Check(id, fp string, r core.Root) error {
	c, e := s.Load()
	if e != nil {
		return e
	}
	t, e := s.Trust()
	if e != nil {
		return e
	}
	a := c.Agents[id]
	if t.Installed[id] != fp || !s.Allowed(t, id, a) || !slices.Contains(a.Roots, r) {
		return core.Untrusted
	}
	if !platform.Regular(r.Path, true) || platform.Canonical(r.Path) != r.Path {
		return core.Denied
	}
	return nil
}
func (s Store) edit(digest string, fn func(*Settings) error) error {
	l, e := platform.Lock(s.Work, "config")
	if e != nil {
		return e
	}
	defer l.Close()
	c, e := s.Load()
	if e != nil {
		return e
	}
	if digest != "" && digest != c.Digest {
		return core.Code("CONFIG_CHANGED")
	}
	if e = fn(&c); e != nil {
		return e
	}
	b, e := toml.Marshal(c)
	if e != nil || len(b) > 1<<20 {
		return core.Config
	}
	return platform.Save(filepath.Join(s.Work, "config.toml"), b)
}
func (s Store) Interval(digest string, n int) error {
	if digest == "" || n < 5 || n > 3600 {
		return core.Invalid
	}
	return s.edit(digest, func(c *Settings) error { c.Interval = n; return nil })
}

// 空目录集合表示禁用，保留旧目录供用户再次确认。
func (s Store) Configure(id, fp string, paths []string) error {
	return s.UpdateRoots(id, fp, paths, "", false)
}
func (s Store) UpdateRoots(id, fp string, paths []string, digest string, allowShared bool) error {
	if !core.AgentID(id) {
		return core.Invalid
	}
	return s.edit(digest, func(c *Settings) error {
		a := c.Agents[id]
		a.Enabled = len(paths) > 0
		if a.Enabled {
			old := a.Roots
			a.Roots = []core.Root{}
			for _, p := range paths {
				if p == "" || platform.Remote(p) || strings.ContainsAny(p, "\x00\r\n") {
					return core.Invalid
				}
				p, e := filepath.Abs(p)
				if e != nil || !platform.Regular(p, true) {
					return core.Denied
				}
				p = platform.Canonical(p)
				work, host := platform.Canonical(s.Work), platform.Canonical(s.Host)
				if platform.Within(p, work) || platform.Within(filepath.Join(work, "logs"), p) || platform.Within(p, host) || platform.Within(host, p) {
					return core.Code("ROOT_OVERLAP")
				}
				if slices.ContainsFunc(a.Roots, func(x core.Root) bool { return x.Path == p }) {
					return core.Code("ROOT_OVERLAP")
				}
				r := core.Root{ID: uuid.NewString(), Path: p}
				for _, x := range old {
					if x.Path == p {
						r = x
					}
				}
				a.Roots = append(a.Roots, r)
			}
		}
		c.Agents[id] = a
		if a.Enabled {
			for _, r := range a.Roots {
				for k, g := range c.Agents {
					if !g.Enabled || (allowShared && k != id) {
						continue
					}
					for _, x := range g.Roots {
						if k == id && x.ID == r.ID && x.Path == r.Path {
							continue
						}
						if platform.Within(x.Path, r.Path) || platform.Within(r.Path, x.Path) {
							return core.Code("ROOT_OVERLAP")
						}
					}
				}
			}
		}
		return s.editTrust(func(t Trust) error {
			if !a.Enabled {
				delete(t.Grants, s.scope(id))
				return nil
			}
			if fp != t.Installed[id] || strings.HasPrefix(id, "custom.") && fp == "" {
				return core.Untrusted
			}
			t.Grants[s.scope(id)] = grant(fp, a)
			return nil
		})
	})
}
