package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"
	"github.com/realli07kkk/tokquill/internal/builtin/claude"
	"github.com/realli07kkk/tokquill/internal/builtin/icode"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
	"github.com/realli07kkk/tokquill/internal/platform"
	"google.golang.org/protobuf/encoding/protowire"
)

var (
	agDBPattern  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.db$`)
	dshLogName   = regexp.MustCompile(`^session(?:\.v([1-9][0-9]*))?\.jsonl(?:\.zstd)?$`)
	codexZstName = regexp.MustCompile(`^rollout-.+\.jsonl\.zst$`)
)

const maxProjectFiles = 32768

type projCacheKey struct {
	agentID  string
	rootPath string
	relPath  string
}

// 缓存保留每个文件提供目录的依据。工作区切换后，保存时的目录可能已经不属于启动指纹。
type directorySource uint8

const (
	inheritedDirectory directorySource = iota // 同一会话中的其他项目键，仅作补充
	savedDirectory                            // 会话元数据只关联一个项目键
	startDirectory                            // 会话启动时明确记录的目录
)

type projectDirectory struct {
	path   string
	source directorySource
}

type projectDirectories map[string]projectDirectory

// 最常见的单项目会话直接存储键和值，多个项目才保留映射。
type projCacheEntry struct {
	key   string
	one   projectDirectory
	stamp projectStamp
	pairs projectDirectories
}

type projectStamp struct {
	size, modified           int64
	extraSize, extraModified int64
}

func projectFileStamp(agentID string, f ingest.File) projectStamp {
	st := projectStamp{size: f.Size, modified: f.ModTime, extraSize: -1}
	var extra string
	switch agentID {
	case "builtin.icode":
		extra = icodeSessionFile(f.Path)
	case "builtin.zcode", "builtin.antigravity":
		extra = f.Path + "-wal"
	default:
		return st
	}
	if info, err := f.Root.Lstat(filepath.FromSlash(extra)); err == nil && info.Mode().IsRegular() && !platform.IsLink(info) {
		st.extraSize, st.extraModified = info.Size(), info.ModTime().UnixNano()
	}
	return st
}

// 缓存同时跟踪影响目录映射的会话元数据或 WAL，不把取消时的部分结果留给下一轮。
func (s *Service) cachedProjectScan(ctx context.Context, agentID string, root core.Root, f ingest.File, out projectDirectories, seen map[projCacheKey]bool, extract func(projectDirectories)) {
	key := projCacheKey{agentID: agentID, rootPath: root.Path, relPath: f.Path}
	var entry projCacheEntry
	hit := false
	if s.rt != nil {
		seen[key] = true
		entry.stamp = projectFileStamp(agentID, f)
		s.rt.projMu.Lock()
		cached, ok := s.rt.projEntries[key]
		s.rt.projMu.Unlock()
		if ok && cached.stamp == entry.stamp {
			entry, hit = cached, true
		}
	}
	if !hit {
		entry.pairs = make(projectDirectories)
		extract(entry.pairs)
		if ctx.Err() != nil {
			return
		}
		if len(entry.pairs) <= 1 {
			for k, v := range entry.pairs {
				entry.key, entry.one = k, v
			}
			entry.pairs = nil
		}
		if s.rt != nil {
			s.rt.projMu.Lock()
			if _, exists := s.rt.projEntries[key]; exists || len(s.rt.projEntries) < maxProjectFiles {
				s.rt.projEntries[key] = entry
			}
			s.rt.projMu.Unlock()
		}
	}
	if entry.key != "" {
		out.merge(entry.key, entry.one)
	}
	for k, v := range entry.pairs {
		out.merge(k, v)
	}
}

// projects 仅从已启用的授权目录实时提取 project_key 对应的本机目录路径，供桌面界面展示。
// 路径不写入 usage.db 或诊断日志，也不会探测未授权目录。
func (s *Service) projects(ctx context.Context) (map[string]string, error) {
	c, err := s.Config.Load()
	if err != nil {
		return nil, err
	}
	t, err := s.Config.Trust()
	if err != nil {
		return nil, err
	}
	out := make(projectDirectories)
	var seen map[projCacheKey]bool
	if s.rt != nil {
		seen = make(map[projCacheKey]bool)
	}
	for id, cfg := range c.Agents {
		if !cfg.Enabled || !s.Config.Allowed(t, id, cfg) {
			continue
		}
		for _, root := range cfg.Roots {
			if ctx.Err() != nil {
				break
			}
			switch id {
			case "builtin.codex":
				s.collectCodexProjects(ctx, root, out, seen)
			case "builtin.claude-code":
				s.collectClaudeProjects(ctx, root, out, seen)
			case "builtin.deepseek-harness":
				s.collectDSHProjects(ctx, root, out, seen)
			case "builtin.zcode":
				s.collectZCodeProjects(ctx, root, out, seen)
			case "builtin.icode":
				s.collectICodeProjects(ctx, root, out, seen)
			case "builtin.antigravity":
				s.collectAntigravityProjects(ctx, root, out, seen)
			}
		}
	}
	if s.rt != nil && ctx.Err() == nil {
		s.rt.projMu.Lock()
		for k := range s.rt.projEntries {
			if !seen[k] {
				delete(s.rt.projEntries, k)
			}
		}
		s.rt.projMu.Unlock()
	}
	return out.paths(), nil
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isDirectoryPath(s string) bool {
	if s == "" || len(s) > 1024 || strings.ContainsAny(s, "\x00\r\n\t\"<>|") {
		return false
	}
	if strings.Contains(s, "://") {
		return false
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `\\`) {
		return len(s) > 1
	}
	return len(s) >= 3 && isASCIIAlpha(s[0]) && s[1] == ':' && (s[2] == '/' || s[2] == '\\')
}

func (dirs projectDirectories) record(key, label string, source directorySource) {
	if dir := cleanWorkspaceLabel(label); isDirectoryPath(dir) {
		dirs.merge(key, projectDirectory{path: dir, source: source})
	}
}

// 只有同等依据的不同目录才互相冲突。空标记会保留到合并结束，保证结果不依赖文件顺序。
func (dirs projectDirectories) merge(key string, next projectDirectory) {
	prev, ok := dirs[key]
	switch {
	case !ok || next.source > prev.source:
		dirs[key] = next
	case next.source == prev.source && next.path != prev.path:
		dirs[key] = projectDirectory{source: prev.source}
	}
}

func (dirs projectDirectories) paths() map[string]string {
	out := make(map[string]string, len(dirs))
	for key, d := range dirs {
		if d.path != "" {
			out[key] = d.path
		}
	}
	return out
}

func scanLines(ctx context.Context, r io.Reader, maxLines int, visit func([]byte) bool) {
	// 与采集共用 BOM、完整行和行长边界，无法读取会话头时不借用后续记录。
	_ = ingest.Lines(ctx, r, func(line []byte) error {
		maxLines--
		if visit(line) || maxLines <= 0 {
			return io.EOF
		}
		return nil
	})
}

func openOptionalZstd(f *os.File, compressed bool) (io.Reader, func(), error) {
	if !compressed {
		return f, func() {}, nil
	}
	dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(128<<20))
	if err != nil {
		return nil, nil, err
	}
	return io.LimitReader(dec, 32<<20), dec.Close, nil
}

func (s *Service) collectCodexProjects(ctx context.Context, root core.Root, out projectDirectories, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		if dir {
			return true, nil
		}
		base := path.Base(p)
		return strings.HasSuffix(base, ".jsonl") || codexZstName.MatchString(base), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan(ctx, "builtin.codex", root, f, out, seen, func(dst projectDirectories) {
			r, closeFn, err := openOptionalZstd(f.File, strings.HasSuffix(f.Path, ".zst"))
			if err != nil {
				return
			}
			defer closeFn()
			scanLines(ctx, r, 32, func(line []byte) bool {
				var rec struct {
					Type    string `json:"type"`
					Payload struct {
						ID  string `json:"id"`
						CWD string `json:"cwd"`
					} `json:"payload"`
				}
				if json.Unmarshal(line, &rec) == nil && rec.Type == "session_meta" && rec.Payload.ID != "" {
					dst.record(core.Key(rec.Payload.CWD), rec.Payload.CWD, startDirectory)
					return true
				}
				return false
			})
		})
		return nil
	})
}

func (s *Service) collectClaudeProjects(ctx context.Context, root core.Root, out projectDirectories, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return dir || strings.HasSuffix(strings.ToLower(p), ".jsonl"), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan(ctx, "builtin.claude-code", root, f, out, seen, func(dst projectDirectories) {
			var start, session string
			scanLines(ctx, f.File, 64, func(line []byte) bool {
				var rec struct {
					Type    string `json:"type"`
					CWD     string `json:"cwd"`
					Session string `json:"sessionId"`
				}
				if json.Unmarshal(line, &rec) != nil || rec.Type != "user" && rec.Type != "assistant" || rec.CWD == "" {
					return false
				}
				if start == "" {
					start, session = rec.CWD, rec.Session
					dst.record(core.Key(start), start, startDirectory)
				} else if rec.Type == "assistant" && rec.CWD != start && rec.Session == session {
					// 已入库的响应以当时的 cwd 为键。只将有效终态的键指回启动目录。
					if sample, _, err := claude.Adapter().New().Line(line, 0); err == nil && sample != nil && sample.Project != nil {
						dst.record(*sample.Project, start, inheritedDirectory)
					}
				}
				return false
			})
		})
		return nil
	})
}

func (s *Service) collectDSHProjects(ctx context.Context, root core.Root, out projectDirectories, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		if dir {
			return !strings.HasPrefix(path.Base(p), ".") && strings.Count(p, "/") < 2, nil
		}
		return dshLogName.MatchString(path.Base(p)), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan(ctx, "builtin.deepseek-harness", root, f, out, seen, func(dst projectDirectories) {
			r, closeFn, err := openOptionalZstd(f.File, strings.HasSuffix(f.Path, ".zstd"))
			if err != nil {
				return
			}
			defer closeFn()
			scanLines(ctx, r, 1, func(line []byte) bool {
				var rec struct {
					Type string `json:"type"`
					ID   string `json:"id"`
					CWD  string `json:"cwd"`
				}
				if json.Unmarshal(line, &rec) == nil && rec.Type == "session" && rec.ID != "" {
					dst.record(core.Key(rec.CWD), rec.CWD, startDirectory)
					return true
				}
				return false
			})
		})
		return nil
	})
}

// 只解码会话级目录字段。通用 path 和工具参数可能指向文件，不能用于项目归属。
type icodeDirectory struct {
	Session       string `json:"session_id"`
	Primary       string `json:"primary_cwd"`
	CWD           string `json:"cwd"`
	WorkspacePath string `json:"workspace_path"`
	WorkspaceDir  string `json:"workspace_dir"`
	WorkspaceRoot string `json:"workspace_root"`
	WorkingDir    string `json:"working_dir"`
}

func (d icodeDirectory) directory() string {
	for _, v := range []string{d.Primary, d.CWD, d.WorkspacePath, d.WorkspaceDir, d.WorkspaceRoot, d.WorkingDir} {
		if dir := cleanWorkspaceLabel(v); isDirectoryPath(dir) {
			return dir
		}
	}
	return ""
}

func icodeSessionFile(events string) string {
	return path.Join(path.Dir(path.Dir(events)), "session.json")
}

func readICodeSessionDir(f ingest.File, session string) string {
	name := filepath.FromSlash(icodeSessionFile(f.Path))
	info, err := f.Root.Lstat(name)
	if err != nil || platform.IsLink(info) || !info.Mode().IsRegular() {
		return ""
	}
	file, err := f.Root.Open(name)
	if err != nil {
		return ""
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return ""
	}
	// 上游先写 meta，再写可能很大的 state。单独解码第一个对象，避免读取整个会话。
	const limit = 512 << 10
	dec := json.NewDecoder(io.LimitReader(file, limit))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return ""
	}
	field, err := dec.Token()
	if err != nil {
		return ""
	}
	var meta icodeDirectory
	if field == "meta" {
		if dec.Decode(&meta) != nil {
			return ""
		}
	} else {
		// 兼容小文件中不同的字段顺序及顶层目录字段，仅读取明确声明的元数据。
		var envelope struct {
			icodeDirectory
			Meta *icodeDirectory `json:"meta"`
		}
		if info.Size() > limit || json.NewDecoder(io.NewSectionReader(file, 0, limit)).Decode(&envelope) != nil {
			return ""
		}
		meta = envelope.icodeDirectory
		if envelope.Meta != nil {
			meta = *envelope.Meta
		}
	}
	if session != "" && meta.Session != "" && session != meta.Session {
		return ""
	}
	return meta.directory()
}

func (s *Service) collectICodeProjects(ctx context.Context, root core.Root, out projectDirectories, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, icode.Adapter().Select, func(f ingest.File) error {
		s.cachedProjectScan(ctx, "builtin.icode", root, f, out, seen, func(dst projectDirectories) {
			var session, startKey, dir string
			var started bool
			keys := make(map[string]bool)
			scanLines(ctx, f.File, 256, func(line []byte) bool {
				var rec struct {
					icodeDirectory
					Version *int   `json:"schema_version"`
					Type    string `json:"event_type"`
					Payload struct {
						icodeDirectory
						Workspace string `json:"workspace_fingerprint"`
						Revision  string `json:"workspace_revision"`
					} `json:"payload"`
				}
				if json.Unmarshal(line, &rec) != nil || rec.Version != nil && *rec.Version < 1 {
					return false
				}
				if rec.Version != nil && *rec.Version > 1 || session != "" && rec.Session != "" && session != rec.Session {
					return true
				}
				var id string
				switch rec.Type {
				case "session.started":
					if !started {
						started, session = true, rec.Session
						if rec.Payload.Workspace != "" {
							startKey = core.Key("icode-workspace", rec.Payload.Workspace)
						}
						dir = rec.Payload.directory()
						if dir == "" {
							dir = rec.directory()
						}
					}
					id = rec.Payload.Workspace
				case "turn.started":
					// 轮次仅提供既有统计键，切换工作目录不改变会话启动目录。
					id = rec.Payload.Revision
				}
				if id != "" {
					keys[core.Key("icode-workspace", id)] = true
				}
				return false
			})
			if len(keys) == 0 {
				return
			}
			explicit := dir != ""
			if !explicit {
				dir = readICodeSessionDir(f, session)
			}
			for key := range keys {
				// session.json 保存的是当前主目录。一个会话出现多个工作区指纹时，
				// 不能用这个目录否定其他会话对某个指纹的明确映射。
				source := inheritedDirectory
				switch {
				case explicit && key == startKey:
					source = startDirectory
				case len(keys) == 1:
					source = savedDirectory
				}
				dst.record(key, dir, source)
			}
		})
		return nil
	})
}

func (s *Service) collectZCodeProjects(ctx context.Context, root core.Root, out projectDirectories, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return !dir && p == "db.sqlite", nil
	}, func(f ingest.File) error {
		s.cachedProjectScan(ctx, "builtin.zcode", root, f, out, seen, func(dst projectDirectories) {
			_ = ingest.ReadSQLite(ctx, f, func(ctx context.Context, db *sql.DB) error {
				// 优先使用会话目录。只有缺失时才用项目表中明确记录的工作区。
				for _, source := range []struct {
					table, key string
					dirs       []string
				}{
					{"session", "project_id", []string{"directory", "cwd", "worktree", "workspace_path", "project_path"}},
					{"project", "id", []string{"worktree", "root_path", "directory", "cwd", "path"}},
				} {
					cols := tableColumns(ctx, db, source.table)
					if !cols[source.key] {
						continue
					}
					var dirCol string
					for _, col := range source.dirs {
						if cols[col] {
							dirCol = col
							break
						}
					}
					if dirCol == "" {
						continue
					}
					// 表和列名均来自上面的固定列表。
					rows, err := db.QueryContext(ctx, "SELECT DISTINCT "+source.key+","+dirCol+" FROM "+source.table)
					if err != nil {
						continue
					}
					for rows.Next() {
						var id, dir string
						if rows.Scan(&id, &dir) != nil || id == "" {
							continue
						}
						key := core.Key("zcode-project", id)
						if source.table == "session" {
							dst.record(key, dir, startDirectory)
						} else {
							dst.record(key, dir, inheritedDirectory)
						}
					}
					rows.Close()
				}
				return nil
			})
		})
		return nil
	})
}

func tableColumns(ctx context.Context, db *sql.DB, table string) map[string]bool {
	cols := make(map[string]bool)
	rows, err := db.QueryContext(ctx, "SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return cols
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			cols[name] = true
		}
	}
	return cols
}

func (s *Service) collectAntigravityProjects(ctx context.Context, root core.Root, out projectDirectories, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return !dir && !strings.Contains(p, "/") && agDBPattern.MatchString(p), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan(ctx, "builtin.antigravity", root, f, out, seen, func(dst projectDirectories) {
			_ = ingest.ReadSQLite(ctx, f, func(ctx context.Context, db *sql.DB) error {
				// 与用量解析器取同一条会话元数据，只接受已知工作区字段。
				var data []byte
				if db.QueryRowContext(ctx, `SELECT data FROM trajectory_metadata_blob WHERE length(data)<=? LIMIT 1`, 16<<20).Scan(&data) != nil {
					return nil
				}
				id := extractProtoBytes(data, 18)
				if len(id) == 0 {
					return nil
				}
				label := cleanWorkspaceLabel(string(id))
				if !isDirectoryPath(label) {
					workspace := extractProtoBytes(data, 9)
					label = string(extractProtoBytes(workspace, 1))
				}
				dst.record(core.Key("antigravity-project", core.Hash(id)), label, startDirectory)
				return nil
			})
		})
		return nil
	})
}

func extractProtoBytes(data []byte, target protowire.Number) []byte {
	for len(data) > 0 {
		id, kind, n := protowire.ConsumeTag(data)
		if n < 0 || !id.IsValid() || kind == protowire.StartGroupType || kind == protowire.EndGroupType {
			return nil
		}
		data = data[n:]
		size := protowire.ConsumeFieldValue(id, kind, data)
		if size < 0 {
			return nil
		}
		if id == target && kind == protowire.BytesType {
			raw, _ := protowire.ConsumeBytes(data)
			return raw
		}
		data = data[size:]
	}
	return nil
}

func cleanWorkspaceLabel(raw string) string {
	if !utf8.ValidString(raw) {
		return ""
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			p := u.Path
			// Windows file:///C:/... 去掉前导斜杠
			if len(p) >= 3 && p[0] == '/' && isASCIIAlpha(p[1]) && p[2] == ':' {
				p = p[1:]
			}
			return p
		}
	}
	return s
}
