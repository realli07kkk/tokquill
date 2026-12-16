// Package antigravity 仅在授权目录中读取公开客户端会话库的用量元数据。
// 不调用运行中的客户端，不访问登录信息、配额、会话正文或旧版二进制会话。
package antigravity

import (
	"context"
	"database/sql"
	"os"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
)

type Adapter struct{}

func (Adapter) Descriptor() core.Descriptor {
	return core.Descriptor{ID: "builtin.antigravity", Version: "0.1.0", Identity: 1, State: 1}
}

func (Adapter) Scan(ctx context.Context, root core.Root, sink agent.Sink) error {
	var supported, legacy bool
	err := ingest.Walk(ctx, root, func(_ *os.Root, name string, dir bool) (bool, error) {
		ext := path.Ext(name)
		id := strings.TrimSuffix(name, ext)
		if dir || len(id) != 36 || uuid.Validate(id) != nil {
			return false, nil
		}
		switch ext {
		case ".db":
			return true, nil
		case ".pb":
			legacy = true
		}
		return false, nil
	}, func(file ingest.File) error {
		if err := ingest.SQLite(ctx, file, sink, query); err != nil {
			return err
		}
		supported = true
		return nil
	})
	if err != nil || !legacy {
		return err
	}
	if !supported {
		return core.Code("UNSUPPORTED_SOURCE")
	}
	return core.Partial
}

const maxRecord = 16 << 20

func query(ctx context.Context, db *sql.DB, emit ingest.Emit) error {
	var tables, hasProject int
	if db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE name IN ('steps','gen_metadata')),
	count(*) FILTER(WHERE name='trajectory_metadata_blob') FROM pragma_table_list WHERE schema='main' AND type='table'`).Scan(&tables, &hasProject) != nil || tables != 2 {
		return core.Code("UNSUPPORTED_SOURCE")
	}
	var project *string
	if hasProject != 0 {
		var data, id []byte
		err := db.QueryRowContext(ctx, `SELECT data FROM trajectory_metadata_blob WHERE length(data)<=? LIMIT 1`, maxRecord).Scan(&data)
		if err != nil && err != sql.ErrNoRows {
			return core.Code("BAD_FORMAT")
		}
		if unpack(data, blob(18, &id)) && len(id) > 0 {
			project = core.Ptr(core.Key("antigravity-project", core.Hash(id)))
		}
	}
	steps, err := stepTimes(ctx, db, emit)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(data)<=? THEN data END FROM gen_metadata ORDER BY idx`, maxRecord)
	if err != nil {
		return core.Code("UNSUPPORTED_SOURCE")
	}
	defer rows.Close()
	for rows.Next() {
		var data sql.RawBytes
		if rows.Scan(&data) != nil {
			return core.Code("BAD_FORMAT")
		}
		if err := emit(decode(data, steps, project)); err != nil {
			return err
		}
	}
	if rows.Err() != nil {
		return core.Code("BAD_FORMAT")
	}
	return ctx.Err()
}

// 同一个响应可以生成多个步骤。只索引请求时间，计数只取生成记录。
func stepTimes(ctx context.Context, db *sql.DB, emit ingest.Emit) (map[string]timing, error) {
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(metadata)<=? THEN metadata END FROM steps WHERE step_type=15 ORDER BY idx`, maxRecord)
	if err != nil {
		return nil, core.Code("UNSUPPORTED_SOURCE")
	}
	defer rows.Close()
	out := map[string]timing{}
	for rows.Next() {
		var data sql.RawBytes
		if rows.Scan(&data) != nil {
			return nil, core.Code("BAD_FORMAT")
		}
		key, t, ok := decodeStep(data)
		if !ok {
			if err := emit(nil, "MALFORMED_RECORD"); err != nil {
				return nil, err
			}
		} else if key != "" && out[key].created == nil {
			if len(out) >= 100000 {
				return nil, core.Code("RESOURCE_LIMIT")
			}
			out[key] = t
		}
	}
	if rows.Err() != nil {
		return nil, core.Code("BAD_FORMAT")
	}
	return out, ctx.Err()
}

func decode(data []byte, steps map[string]timing, project *string) (*ingest.Sample, string) {
	var chat, stats, start, created, model []byte
	var u usage
	if len(data) == 0 || !unpack(data, blob(1, &chat)) || !unpack(chat, blob(4, &stats), blob(9, &start), blob(19, &model)) ||
		!unpack(start, blob(4, &created)) || !u.decode(stats) {
		return nil, "MALFORMED_RECORD"
	}
	if !u.counts() {
		return nil, "PARTIAL_USAGE"
	}
	if len(u.id) == 0 {
		return nil, "AMBIGUOUS_ID"
	}
	id := core.Hash(u.id)
	step := steps[id]
	at := timestamp(created)
	if at == nil {
		at = step.created
	}
	if at == nil {
		return nil, "MALFORMED_RECORD"
	}
	// 复制、分叉后的不同会话库会带有同一个响应，事件身份不依赖数据库名和行号。
	ev := &ingest.Sample{Latency: step.duration, Event: core.Event{
		Key: core.Key("antigravity-v1", id), At: *at, Project: project,
		// 生成记录可能先于步骤完成。关联键从首次采集起固定，时延可以后到。
		Link: core.Ptr(id), Input: u.input, Output: u.output, Read: u.read, Write: u.write,
	}}
	if len(model) > 96 || !core.Model(string(model)) {
		return ev, "UNKNOWN_MODEL"
	}
	ev.Model = core.Ptr(string(model))
	return ev, ""
}
