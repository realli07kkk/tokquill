// Package zcode 读取会话库的模型调用事实，不累加轮次、消息或工具汇总。
package zcode

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"

	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/ingest"
)

type Adapter struct{}

func (Adapter) Descriptor() core.Descriptor {
	return core.Descriptor{ID: "builtin.zcode", Version: "0.1.0", Identity: 1, State: 1}
}

func (Adapter) Scan(ctx context.Context, root core.Root, sink agent.Sink) error {
	found := false
	err := ingest.Walk(ctx, root, func(_ *os.Root, path string, dir bool) (bool, error) {
		return !dir && path == "db.sqlite", nil
	}, func(f ingest.File) error {
		found = true
		return ingest.SQLite(ctx, f, sink, query)
	})
	if err == nil && !found {
		return core.Code("UNSUPPORTED_SOURCE")
	}
	return err
}

// raw_usage_json 用来区分上游 integer() 填入的 0 和供应商明确返回的 0。
// 只读取用量字段和项目标识，不选择消息、错误描述或供应商元数据。
const usageSQL = `SELECT u.id,u.session_id,s.project_id,u.model_id,u.status,u.started_at,u.duration_ms,
 u.input_tokens,u.output_tokens,u.cache_read_input_tokens,u.cache_creation_input_tokens,
 CASE WHEN length(CAST(u.raw_usage_json AS BLOB)) > 65536 THEN '!' ELSE u.raw_usage_json END
 FROM model_usage AS u LEFT JOIN session AS s ON s.id=u.session_id
 WHERE u.status <> 'running' OR u.status IS NULL ORDER BY u.rowid`

type usage struct {
	Input  *int64 `json:"inputTokens"`
	Output *int64 `json:"outputTokens"`
	Read   *int64 `json:"cacheReadTokens"`
	Write  *int64 `json:"cacheWriteTokens"`
}

func query(ctx context.Context, db *sql.DB, emit ingest.Emit) error {
	var tables int
	if db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_list WHERE schema='main' AND type='table' AND name IN ('model_usage','session')`).Scan(&tables) != nil || tables != 2 {
		return core.Code("UNSUPPORTED_SOURCE")
	}
	rows, err := db.QueryContext(ctx, usageSQL)
	if err != nil {
		return core.Code("UNSUPPORTED_SOURCE")
	}
	defer rows.Close()
	for rows.Next() {
		if err := emit(decode(rows)); err != nil {
			return err
		}
	}
	if rows.Err() != nil {
		return core.Code("BAD_FORMAT")
	}
	return ctx.Err()
}

func decode(rows *sql.Rows) (*ingest.Sample, string) {
	var id, session, model, status string
	var project *string
	var at int64
	var duration *int64
	var u usage
	var raw []byte
	if rows.Scan(&id, &session, &project, &model, &status, &at, &duration, &u.Input, &u.Output, &u.Read, &u.Write, &raw) != nil {
		return nil, "MALFORMED_RECORD"
	}
	if session == "" || id == "" {
		return nil, "AMBIGUOUS_ID"
	}
	switch status {
	case "completed", "error", "cancelled":
	default:
		return nil, "MALFORMED_RECORD"
	}
	var reported usage
	if raw != nil && json.Unmarshal(raw, &reported) != nil {
		return nil, "MALFORMED_RECORD"
	}
	for _, pair := range []struct {
		col   **int64
		value *int64
	}{
		{&u.Input, reported.Input}, {&u.Output, reported.Output}, {&u.Read, reported.Read}, {&u.Write, reported.Write},
	} {
		v := *pair.col
		if pair.value != nil {
			if v != nil && *v != *pair.value {
				return nil, "MALFORMED_RECORD"
			}
			*pair.col = pair.value
		} else if v != nil && *v == 0 {
			*pair.col = nil
		}
		if v != nil && (*v < 0 || *v > core.Max) {
			return nil, "MALFORMED_RECORD"
		}
	}
	if u.Input == nil && u.Output == nil && u.Read == nil && u.Write == nil {
		return nil, "PARTIAL_USAGE"
	}
	ev := &ingest.Sample{Latency: duration, Event: core.Event{
		Key: core.Key("zcode-v1", session, id), At: at, InputTotal: u.Input, Read: u.Read, Write: u.Write, Output: u.Output,
	}}
	if project != nil && *project != "" {
		ev.Project = core.Ptr(core.Key("zcode-project", *project))
	}
	// ZCode 4.2 的 inputTokens 已经含缓存，输出也已含推理。
	// 写入器在输入为零但有缓存时采用两项缓存之和。缺失字段不补零。
	if u.Input != nil && u.Read != nil && u.Write != nil {
		cache := *u.Read + *u.Write
		if *u.Input == 0 {
			ev.InputTotal = core.Ptr(cache)
		}
		ev.Input = core.Ptr(*ev.InputTotal - cache)
	}
	if !core.Model(model) {
		return ev, "UNKNOWN_MODEL"
	}
	ev.Model = &model
	return ev, ""
}
