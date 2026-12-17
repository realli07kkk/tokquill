package service

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
	"google.golang.org/protobuf/encoding/protowire"
)

var (
	agDBPattern  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.db$`)
	dshLogName   = regexp.MustCompile(`^session(?:\.v([1-9][0-9]*))?\.jsonl(?:\.zstd)?$`)
	codexZstName = regexp.MustCompile(`^rollout-.+\.jsonl\.zst$`)
)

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
				collectCodexProjects(ctx, root, out)
			case "builtin.claude-code":
				collectClaudeProjects(ctx, root, out)
			case "builtin.deepseek-harness":
				collectDSHProjects(ctx, root, out)
			case "builtin.zcode":
				collectZCodeProjects(ctx, root, out)
			case "builtin.icode":
				collectICodeProjects(ctx, root, out)
			case "builtin.antigravity":
				collectAntigravityProjects(ctx, root, out)
			}
		}
	}
	return out, nil
}

func recordProject(out map[string]string, key, label string) {
	label = strings.TrimSpace(label)
	if label == "" || !utf8.ValidString(label) {
		return
	}
	if _, exists := out[key]; !exists {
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

func collectCodexProjects(ctx context.Context, root core.Root, out map[string]string) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		if dir {
			return true, nil
		}
		base := path.Base(p)
		return strings.HasSuffix(base, ".jsonl") || codexZstName.MatchString(base), nil
	}, func(f ingest.File) error {
		r, closeFn, err := openOptionalZstd(f.File, strings.HasSuffix(f.Path, ".zst"))
		if err != nil {
			return nil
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
				recordProject(out, core.Key(rec.Payload.CWD), rec.Payload.CWD)
				return true
			}
			return false
		})
		return nil
	})
}

func collectClaudeProjects(ctx context.Context, root core.Root, out map[string]string) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return dir || strings.HasSuffix(p, ".jsonl"), nil
	}, func(f ingest.File) error {
		scanLines(ctx, f.File, 64, func(line []byte) bool {
			var rec struct {
				CWD string `json:"cwd"`
			}
			if json.Unmarshal(line, &rec) == nil && rec.CWD != "" {
				recordProject(out, core.Key(rec.CWD), rec.CWD)
				return true
			}
			return false
		})
		return nil
	})
}

func collectDSHProjects(ctx context.Context, root core.Root, out map[string]string) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		if dir {
			return !strings.HasPrefix(path.Base(p), ".") && strings.Count(p, "/") < 2, nil
		}
		return dshLogName.MatchString(path.Base(p)), nil
	}, func(f ingest.File) error {
		r, closeFn, err := openOptionalZstd(f.File, strings.HasSuffix(f.Path, ".zstd"))
		if err != nil {
			return nil
		}
		defer closeFn()
		scanLines(ctx, r, 4, func(line []byte) bool {
			var rec struct {
				Type string `json:"type"`
				CWD  string `json:"cwd"`
			}
			if json.Unmarshal(line, &rec) == nil && rec.Type == "session" && rec.CWD != "" {
				recordProject(out, core.Key(rec.CWD), rec.CWD)
				return true
			}
			return false
		})
		return nil
	})
}

func collectICodeProjects(ctx context.Context, root core.Root, out map[string]string) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		if dir {
			return !strings.HasPrefix(path.Base(p), ".") && strings.Count(p, "/") < 2, nil
		}
		return p == "trajectory/events.jsonl" || strings.HasSuffix(p, "/trajectory/events.jsonl"), nil
	}, func(f ingest.File) error {
		scanLines(ctx, f.File, 128, func(line []byte) bool {
			var rec struct {
				Type    string `json:"event_type"`
				Payload struct {
					Workspace     string `json:"workspace_fingerprint"`
					Revision      string `json:"workspace_revision"`
					WorkspacePath string `json:"workspace_path"`
					CWD           string `json:"cwd"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &rec) != nil {
				return false
			}
			switch rec.Type {
			case "session.started":
				if rec.Payload.Workspace != "" {
					label := rec.Payload.Workspace
					if rec.Payload.WorkspacePath != "" {
						label = rec.Payload.WorkspacePath
					} else if rec.Payload.CWD != "" {
						label = rec.Payload.CWD
					}
					recordProject(out, core.Key("icode-workspace", rec.Payload.Workspace), label)
				}
			case "turn.started":
				if rec.Payload.Revision != "" {
					label := rec.Payload.Revision
					if rec.Payload.CWD != "" {
						label = rec.Payload.CWD
					}
					recordProject(out, core.Key("icode-workspace", rec.Payload.Revision), label)
				}
			}
			return false
		})
		return nil
	})
}

func collectZCodeProjects(ctx context.Context, root core.Root, out map[string]string) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return !dir && p == "db.sqlite", nil
	}, func(f ingest.File) error {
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
								recordProject(out, core.Key("zcode-project", id), dir.String)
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
						recordProject(out, core.Key("zcode-project", id), dir)
					} else {
						recordProject(out, core.Key("zcode-project", id), id)
					}
				}
			}
			return nil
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

func collectAntigravityProjects(ctx context.Context, root core.Root, out map[string]string) {
	_ = ingest.Walk(ctx, root, func(_ *os.Root, p string, dir bool) (bool, error) {
		return !dir && !strings.Contains(p, "/") && agDBPattern.MatchString(p), nil
	}, func(f ingest.File) error {
		_ = ingest.ReadSQLite(ctx, f, func(ctx context.Context, db *sql.DB) error {
			var data []byte
			err := db.QueryRowContext(ctx, `SELECT data FROM trajectory_metadata_blob WHERE length(data)<=? LIMIT 1`, 16<<20).Scan(&data)
			if err != nil || len(data) == 0 {
				return nil
			}
			id := extractProtoBytes(data, 18)
			if len(id) == 0 {
				return nil
			}
			key := core.Key("antigravity-project", core.Hash(id))
			if label := cleanWorkspaceLabel(id); label != "" {
				recordProject(out, key, label)
			}
			return nil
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
			if decoded, err := url.PathUnescape(u.Path); err == nil {
				return decoded
			}
			return u.Path
		}
	}
	return s
}
