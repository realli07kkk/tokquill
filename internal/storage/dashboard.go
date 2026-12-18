package storage

import (
	"context"
	"database/sql"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/realli07kkk/tokquill/internal/core"
)

// Dashboard 在同一个快照里汇总当前页面需要的维度。每个维度与单独 Overview 的统计口径相同。
// history 使用日、项目、模型三维；总览使用时间轴、当前分组和模型。catalog 只去掉模型筛选。
func (d *DB) Dashboard(ctx context.Context, f Filter) (map[string]Overview, error) {
	lo, hi, err := f.bounds()
	if err != nil {
		return nil, err
	}
	axis := "day"
	group := f.Group
	switch group {
	case "history":
		group = "project"
	case "model", "agent", "project":
		if hi-lo == 1 {
			axis = "hour"
		}
	default:
		return nil, core.Invalid
	}
	groups := map[string]rollup{axis: {}, group: {}, "model": {}}
	if f.Model != "" {
		groups["catalog"] = rollup{}
	}
	var total, catalog counts
	at := time.Now().UnixMilli()
	if d != nil {
		tx, err := d.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, classify(err)
		}
		defer tx.Rollback()
		matchModel := f.Model
		if matchModel == "~" {
			matchModel = ""
		}
		columns := func(when, dimension, model string, row *counts) error {
			if f.Model != "" {
				if err := catalog.include(row); err != nil {
					return err
				}
				groups["catalog"].append(model, row)
				if model != matchModel {
					return nil
				}
			}
			if err := total.include(row); err != nil {
				return err
			}
			groups[axis].append(when, row)
			groups["model"].append(model, row)
			if group != "model" {
				groups[group].append(dimension, row)
			}
			return nil
		}
		unfiltered := f
		unfiltered.Model = ""
		if err := streamUsage(ctx, tx, unfiltered, lo, hi, axis, group, columns); err != nil {
			return nil, classify(err)
		}
		if err := tx.Commit(); err != nil {
			return nil, classify(err)
		}
	}
	out := make(map[string]Overview, len(groups))
	for dimension, buckets := range groups {
		if err := ctx.Err(); err != nil {
			return nil, classify(err)
		}
		sum := total
		if dimension == "catalog" {
			sum = catalog
		}
		keys := make([]string, 0, len(buckets))
		for k := range buckets {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		o := Overview{Bucket: sum.bucket(""), At: at, Groups: make([]Bucket, 0, len(keys))}
		for _, k := range keys {
			if err := ctx.Err(); err != nil {
				return nil, classify(err)
			}
			o.Groups = append(o.Groups, buckets[k].bucket(k))
		}
		out[dimension] = o
	}
	return out, nil
}

type rollup map[string]*counts

// 所有计数非负，先在总量上检查溢出，子集累加必然也在范围内。
func (c *counts) include(row *counts) error {
	for i, v := range row {
		if v < 0 || v > math.MaxInt64-c[i] {
			return core.Overflow
		}
		c[i] += v
	}
	return nil
}

func (r rollup) append(key string, row *counts) {
	if c := r[key]; c != nil {
		for i, v := range row {
			c[i] += v
		}
	} else {
		first := *row
		r[key] = &first
	}
}

type addUsage func(when, dimension, model string, row *counts) error

func streamUsage(ctx context.Context, tx *sql.Tx, f Filter, lo, hi int64, axis, group string, add addUsage) error {
	clause, params := f.where()
	// 只读取当前维度，尤其避免模型和 Agent 分组为每条事件分配项目摘要。
	dim := "''"
	switch group {
	case "project":
		dim = "coalesce(project_key,'')"
	case "agent":
		dim = "agent_id"
	}
	// 旧日桶保留原 UTC 日期，按小时展示时仅计入空键。
	var archived strings.Builder
	archived.WriteString("SELECT day," + dim + ",model,event_count")
	for _, n := range names {
		archived.WriteString("," + n + "_sum," + n + "_known")
	}
	archived.WriteString(" FROM daily_usage_groups WHERE day>=? AND day<?" + clause)
	rows, e := tx.QueryContext(ctx, archived.String(), append([]any{lo, hi}, params...)...)
	if e != nil {
		return e
	}
	var c counts
	var day, ms int64
	var dimension, model string
	dest := []any{&day, &dimension, &model}
	for i := range c {
		dest = append(dest, &c[i])
	}
	var label string
	var prevDay int64 = math.MinInt64
	for rows.Next() {
		if e = rows.Scan(dest...); e != nil {
			rows.Close()
			return e
		}
		if axis == "day" && day != prevDay {
			prevDay = day
			label = Date(day)
		}
		if e = add(label, dimension, model, &c); e != nil {
			rows.Close()
			return e
		}
	}
	if e = rows.Close(); e != nil {
		return e
	}
	if e = rows.Err(); e != nil {
		return e
	}

	offset := int64(f.TZOffset) * 60000
	where, params, e := detailRange(ctx, tx, f, lo, hi)
	if e != nil {
		return e
	}
	q := "SELECT at_ms," + dim + ",coalesce(model,'')," + strings.Join(names, ",") + " FROM usage_events" + where
	rows, e = tx.QueryContext(ctx, q, params...)
	if e != nil {
		return e
	}
	defer rows.Close()
	var values [6]sql.NullInt64
	dest = []any{&ms, &dimension, &model}
	for i := range values {
		dest = append(dest, &values[i])
	}
	unit, format := core.Day, time.DateOnly
	if axis == "hour" {
		unit = 3600000
		format = "2006-01-02 15"
	}
	labels := map[int64]string{}
	for rows.Next() {
		if e = rows.Scan(dest...); e != nil {
			return e
		}
		c = counts{1}
		for i, val := range values {
			if val.Valid {
				c[2*i+1] = val.Int64
				c[2*i+2] = 1
			}
		}
		local := ms + offset
		slot := local / unit
		if local < 0 && local%unit != 0 {
			slot--
		}
		key, ok := labels[slot]
		if !ok {
			key = time.UnixMilli(local).UTC().Format(format)
			labels[slot] = key
		}
		if e = add(key, dimension, model, &c); e != nil {
			return e
		}
	}
	return rows.Err()
}
