package service

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"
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

type projCacheKey struct {
	agentID  string
	rootPath string
	relPath  string
}

type projCacheEntry struct {
	stamp ingest.FileStamp
	pairs map[string]string
}

func fileStampFor(f ingest.File, checkWAL bool) ingest.FileStamp {
	st := ingest.FileStamp{Size: f.Size, ModTimeNs: f.ModTime}
	if checkWAL {
		if wal, err := f.Root.Lstat(filepath.FromSlash(f.Path) + "-wal"); err == nil {
			st.HasWAL = true
			st.WALSize = wal.Size()
			st.WALModTimeNs = wal.ModTime().UnixNano()
		}
	}
	return st
}

// cachedProjectScan 按文件与可选 WAL 元数据在内存中增量缓存解析出的项目目录映射，避免每次定时刷新重扫全盘日志。
func (s *Service) cachedProjectScan(agentID string, root core.Root, f ingest.File, checkWAL bool, out map[string]string, seen map[projCacheKey]bool, extract func(map[string]string)) {
	key := projCacheKey{agentID: agentID, rootPath: root.Path, relPath: f.Path}
	if seen != nil {
		seen[key] = true
	}
	if s.rt == nil {
		extract(out)
		return
	}
	stamp := fileStampFor(f, checkWAL)
	s.rt.projMu.Lock()
	entry, ok := s.rt.projEntries[key]
	s.rt.projMu.Unlock()
	if ok && entry.stamp == stamp {
		for k, v := range entry.pairs {
			recordProject(out, k, v)
		}
		return
	}
	local := make(map[string]string)
	extract(local)
	for k, v := range local {
		recordProject(out, k, v)
	}
	s.rt.projMu.Lock()
	s.rt.projEntries[key] = projCacheEntry{stamp: stamp, pairs: local}
	s.rt.projMu.Unlock()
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
	out := make(map[string]string)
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
				return out, nil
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
	return out, nil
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

func recordProject(out map[string]string, key, label string) {
	label = strings.TrimSpace(label)
	if label == "" || !utf8.ValidString(label) {
		return
	}
	if prev, exists := out[key]; !exists || (!isDirectoryPath(prev) && isDirectoryPath(label)) {
		out[key] = label
	}
}

func scanLines(ctx context.Context, r io.Reader, maxLines int, visit func([]byte) bool) {
	br := bufio.NewReaderSize(r, 64*1024)
	for i := 0; i < maxLines; i++ {
		if ctx.Err() != nil {
			return
		}
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			if len(line) <= 1<<20 && visit(line) {
				return
			}
		}
		if err != nil {
			return
		}
	}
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

func (s *Service) collectCodexProjects(ctx context.Context, root core.Root, out map[string]string, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		if dir {
			return true, nil
		}
		base := path.Base(p)
		return strings.HasSuffix(base, ".jsonl") || codexZstName.MatchString(base), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan("builtin.codex", root, f, false, out, seen, func(dst map[string]string) {
			r, closeFn, err := openOptionalZstd(f.File, strings.HasSuffix(f.Path, ".zst"))
			if err != nil {
				return
			}
			defer closeFn()
			scanLines(ctx, r, 32, func(line []byte) bool {
				var rec struct {
					Type    string `json:"type"`
					Payload struct {
						CWD string `json:"cwd"`
					} `json:"payload"`
				}
				if json.Unmarshal(line, &rec) == nil && rec.Type == "session_meta" && rec.Payload.CWD != "" {
					recordProject(dst, core.Key(rec.Payload.CWD), rec.Payload.CWD)
					return true
				}
				return false
			})
		})
		return nil
	})
}

func (s *Service) collectClaudeProjects(ctx context.Context, root core.Root, out map[string]string, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return dir || strings.HasSuffix(p, ".jsonl"), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan("builtin.claude-code", root, f, false, out, seen, func(dst map[string]string) {
			scanLines(ctx, f.File, 64, func(line []byte) bool {
				var rec struct {
					CWD string `json:"cwd"`
				}
				if json.Unmarshal(line, &rec) == nil && rec.CWD != "" {
					recordProject(dst, core.Key(rec.CWD), rec.CWD)
					return true
				}
				return false
			})
		})
		return nil
	})
}

func (s *Service) collectDSHProjects(ctx context.Context, root core.Root, out map[string]string, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		if dir {
			return !strings.HasPrefix(path.Base(p), ".") && strings.Count(p, "/") < 2, nil
		}
		return dshLogName.MatchString(path.Base(p)), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan("builtin.deepseek-harness", root, f, false, out, seen, func(dst map[string]string) {
			r, closeFn, err := openOptionalZstd(f.File, strings.HasSuffix(f.Path, ".zstd"))
			if err != nil {
				return
			}
			defer closeFn()
			scanLines(ctx, r, 4, func(line []byte) bool {
				var rec struct {
					Type string `json:"type"`
					CWD  string `json:"cwd"`
				}
				if json.Unmarshal(line, &rec) == nil && rec.Type == "session" && rec.CWD != "" {
					recordProject(dst, core.Key(rec.CWD), rec.CWD)
					return true
				}
				return false
			})
		})
		return nil
	})
}

var icodePathKeys = map[string]bool{
	"workspace_path":    true,
	"workspace_dir":     true,
	"workspace_root":    true,
	"workspace":         true,
	"project_path":      true,
	"project_dir":       true,
	"project_root":      true,
	"working_dir":       true,
	"working_directory": true,
	"work_dir":          true,
	"cwd":               true,
	"repo_root":         true,
	"repo_path":         true,
	"root_path":         true,
	"root_dir":          true,
	"directory":         true,
	"path":              true,
}

func extractDirFromValue(v any, depth int) string {
	if depth > 4 || v == nil {
		return ""
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	for k, val := range obj {
		if s, ok := val.(string); ok && icodePathKeys[strings.ToLower(k)] {
			if cleaned := cleanWorkspaceLabel([]byte(s)); isDirectoryPath(cleaned) {
				return cleaned
			}
		}
	}
	for _, val := range obj {
		if sub, ok := val.(map[string]any); ok {
			if found := extractDirFromValue(sub, depth+1); found != "" {
				return found
			}
		}
	}
	return ""
}

func extractJSONDirPath(raw []byte) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	return extractDirFromValue(v, 0)
}

func readSiblingSessionDir(root *os.Root, eventsRelPath string) string {
	if root == nil {
		return ""
	}
	trajDir := path.Dir(eventsRelPath)
	sessDir := path.Dir(trajDir)
	dirs := []string{sessDir}
	if trajDir != sessDir {
		dirs = append(dirs, trajDir)
	}
	for _, dir := range dirs {
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(strings.ToLower(name), ".json") {
				continue
			}
			rel := name
			if dir != "." {
				rel = dir + "/" + name
			}
			info, err := root.Lstat(filepath.FromSlash(rel))
			if err != nil || platform.IsLink(info) || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 512<<10 {
				continue
			}
			f, err := root.Open(filepath.FromSlash(rel))
			if err != nil {
				continue
			}
			raw, err := io.ReadAll(io.LimitReader(f, 512<<10))
			f.Close()
			if err != nil {
				continue
			}
			if found := extractJSONDirPath(raw); found != "" {
				return found
			}
		}
	}
	return ""
}

func (s *Service) collectICodeProjects(ctx context.Context, root core.Root, out map[string]string, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		if dir {
			return !strings.HasPrefix(path.Base(p), ".") && strings.Count(p, "/") < 2, nil
		}
		return p == "trajectory/events.jsonl" || strings.HasSuffix(p, "/trajectory/events.jsonl"), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan("builtin.icode", root, f, false, out, seen, func(dst map[string]string) {
			type binding struct {
				key      string
				rawID    string
				explicit string
			}
			var bindings []binding
			sessionDir := ""
			scanLines(ctx, f.File, 256, func(line []byte) bool {
				var rec struct {
					Type    string `json:"event_type"`
					CWD     string `json:"cwd"`
					Payload struct {
						Workspace     string `json:"workspace_fingerprint"`
						Revision      string `json:"workspace_revision"`
						WorkspacePath string `json:"workspace_path"`
						WorkspaceDir  string `json:"workspace_dir"`
						WorkspaceRoot string `json:"workspace_root"`
						WorkingDir    string `json:"working_dir"`
						CWD           string `json:"cwd"`
					} `json:"payload"`
				}
				if json.Unmarshal(line, &rec) != nil {
					return false
				}
				lineDir := ""
				for _, cand := range []string{
					rec.Payload.WorkspacePath,
					rec.Payload.WorkspaceDir,
					rec.Payload.WorkspaceRoot,
					rec.Payload.WorkingDir,
					rec.Payload.CWD,
					rec.CWD,
				} {
					if cleaned := cleanWorkspaceLabel([]byte(cand)); isDirectoryPath(cleaned) {
						lineDir = cleaned
						break
					}
				}
				if lineDir == "" && sessionDir == "" {
					lineDir = extractJSONDirPath(line)
				}
				if lineDir != "" && sessionDir == "" {
					sessionDir = lineDir
				}
				switch rec.Type {
				case "session.started":
					if rec.Payload.Workspace != "" {
						bindings = append(bindings, binding{
							key:      core.Key("icode-workspace", rec.Payload.Workspace),
							rawID:    rec.Payload.Workspace,
							explicit: lineDir,
						})
					}
				case "turn.started":
					if rec.Payload.Revision != "" {
						bindings = append(bindings, binding{
							key:      core.Key("icode-workspace", rec.Payload.Revision),
							rawID:    rec.Payload.Revision,
							explicit: lineDir,
						})
					}
				}
				return false
			})
			if sessionDir == "" && len(bindings) > 0 {
				sessionDir = readSiblingSessionDir(f.Root, f.Path)
			}
			for _, b := range bindings {
				label := b.explicit
				if label == "" {
					label = sessionDir
				}
				if label == "" {
					label = b.rawID
				}
				recordProject(dst, b.key, label)
			}
		})
		return nil
	})
}

func (s *Service) collectZCodeProjects(ctx context.Context, root core.Root, out map[string]string, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return !dir && p == "db.sqlite", nil
	}, func(f ingest.File) error {
		s.cachedProjectScan("builtin.zcode", root, f, true, out, seen, func(dst map[string]string) {
			_ = ingest.ReadSQLite(ctx, f, func(ctx context.Context, db *sql.DB) error {
				// 优先从 project 表的目录列映射 project_id -> 本地目录路径，缺失时回退到 session 列。
				projCols := tableColumns(ctx, db, "project")
				for _, col := range []string{"worktree", "path", "root_path", "directory", "cwd"} {
					if projCols["id"] && projCols[col] {
						rows, err := db.QueryContext(ctx, "SELECT id,"+col+" FROM project WHERE id IS NOT NULL AND id<>''")
						if err == nil {
							for rows.Next() {
								var id string
								var dir sql.NullString
								if rows.Scan(&id, &dir) == nil && dir.Valid && dir.String != "" {
									recordProject(dst, core.Key("zcode-project", id), dir.String)
								}
							}
							rows.Close()
						}
						break
					}
				}
				sessCols := tableColumns(ctx, db, "session")
				if !sessCols["project_id"] {
					return nil
				}
				dirCol := ""
				for _, col := range []string{"directory", "cwd", "worktree", "workspace_path", "project_path"} {
					if sessCols[col] {
						dirCol = col
						break
					}
				}
				q := "SELECT DISTINCT project_id,'' FROM session WHERE project_id IS NOT NULL AND project_id<>''"
				if dirCol != "" {
					q = "SELECT DISTINCT project_id,coalesce(" + dirCol + ",'') FROM session WHERE project_id IS NOT NULL AND project_id<>''"
				}
				rows, err := db.QueryContext(ctx, q)
				if err != nil {
					return nil
				}
				defer rows.Close()
				for rows.Next() {
					var id, dir string
					if rows.Scan(&id, &dir) == nil && id != "" {
						if dir != "" {
							recordProject(dst, core.Key("zcode-project", id), dir)
						} else {
							recordProject(dst, core.Key("zcode-project", id), id)
						}
					}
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

func (s *Service) collectAntigravityProjects(ctx context.Context, root core.Root, out map[string]string, seen map[projCacheKey]bool) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return !dir && !strings.Contains(p, "/") && agDBPattern.MatchString(p), nil
	}, func(f ingest.File) error {
		s.cachedProjectScan("builtin.antigravity", root, f, true, out, seen, func(dst map[string]string) {
			_ = ingest.ReadSQLite(ctx, f, func(ctx context.Context, db *sql.DB) error {
				rows, err := db.QueryContext(ctx, `SELECT data FROM trajectory_metadata_blob WHERE length(data)<=? LIMIT 8`, 16<<20)
				if err != nil {
					return nil
				}
				defer rows.Close()
				for rows.Next() {
					var data []byte
					if rows.Scan(&data) != nil || len(data) == 0 {
						continue
					}
					id := extractProtoBytes(data, 18)
					if len(id) == 0 {
						continue
					}
					key := core.Key("antigravity-project", core.Hash(id))
					label := cleanWorkspaceLabel(id)
					if !isDirectoryPath(label) {
						// field 18 常为工作区 UUID；继续在同条元数据 protobuf 内提取 file:// 工作区目录或绝对路径。
						budget := 4096
						uri, absPath := extractProtoWorkspaceDir(data, 0, &budget)
						if uri != "" {
							label = uri
						} else if absPath != "" {
							label = absPath
						}
					}
					if label != "" {
						recordProject(dst, key, label)
					}
				}
				return nil
			})
		})
		return nil
	})
}

func isCleanAbsolutePath(raw []byte) bool {
	if len(raw) < 2 || len(raw) > 512 || !utf8.Valid(raw) {
		return false
	}
	for _, r := range string(raw) {
		if unicode.IsControl(r) {
			return false
		}
	}
	return isDirectoryPath(strings.TrimSpace(string(raw)))
}

// extractProtoWorkspaceDir 仅遍历 trajectory_metadata_blob 的 protobuf 线格式，优先返回嵌套的 file:// 工作区目录。
func extractProtoWorkspaceDir(data []byte, depth int, budget *int) (string, string) {
	if depth > 6 || *budget <= 0 {
		return "", ""
	}
	bestAbs := ""
	for len(data) > 0 && *budget > 0 {
		*budget--
		id, kind, n := protowire.ConsumeTag(data)
		if n < 0 || !id.IsValid() || kind == protowire.StartGroupType || kind == protowire.EndGroupType {
			return "", ""
		}
		data = data[n:]
		size := protowire.ConsumeFieldValue(id, kind, data)
		if size < 0 {
			return "", ""
		}
		if kind == protowire.BytesType {
			raw, m := protowire.ConsumeBytes(data)
			if m >= 0 && len(raw) > 0 {
				if bytes.HasPrefix(raw, []byte("file://")) {
					if lbl := cleanWorkspaceLabel(raw); isDirectoryPath(lbl) {
						return lbl, ""
					}
				} else if bestAbs == "" && isCleanAbsolutePath(raw) {
					bestAbs = cleanWorkspaceLabel(raw)
				} else if depth < 6 && len(raw) >= 4 && len(raw) <= 2<<20 {
					uri, abs := extractProtoWorkspaceDir(raw, depth+1, budget)
					if uri != "" {
						return uri, ""
					}
					if bestAbs == "" && abs != "" {
						bestAbs = abs
					}
				}
			}
		}
		data = data[size:]
	}
	return "", bestAbs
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

func cleanWorkspaceLabel(raw []byte) string {
	if !utf8.Valid(raw) {
		return ""
	}
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			p := u.Path
			if decoded, err := url.PathUnescape(u.Path); err == nil {
				p = decoded
			}
			// Windows file:///C:/... 去掉前导斜杠
			if len(p) >= 3 && p[0] == '/' && isASCIIAlpha(p[1]) && p[2] == ':' {
				p = p[1:]
			}
			return p
		}
	}
	return s
}
