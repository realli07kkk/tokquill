package service

import (
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/external"
)

// 路径只通过桌面设置请求返回。状态、命令行列表与诊断不附带用户目录。
type Settings struct {
	Workspace    string            `json:"workspace"`
	Config       config.Settings   `json:"config"`
	DefaultDirs  map[string]string `json:"default_dirs"`
	Fingerprints map[string]string `json:"fingerprints"`
}

func (s *Service) defaultDirectory(id string, t config.Trust) string {
	if item := s.Registry.Get(id); item.Adapter != nil {
		return item.Dirs.Resolve()
	}
	if fp := t.Installed[id]; fp != "" {
		if m, ok := external.Metadata(s.Config.Host, id, fp); ok {
			return agent.HomeDirectory(m.DefaultDir)
		}
	}
	return ""
}

func (s *Service) settings() (Settings, error) {
	c, err := s.Config.Load()
	if err != nil {
		return Settings{}, err
	}
	t, err := s.Config.Trust()
	if err != nil {
		return Settings{}, err
	}
	dirs := make(map[string]string)
	for id := range s.Registry.IDs() {
		dirs[id] = s.defaultDirectory(id, t)
	}
	for id := range t.Installed {
		dirs[id] = s.defaultDirectory(id, t)
	}
	return Settings{Workspace: s.Config.Work, Config: c, DefaultDirs: dirs, Fingerprints: t.Installed}, nil
}
