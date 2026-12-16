// Package core 定义两类适配器共享的不可变用量事实。
package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const Max int64 = 1<<53 - 1
const Day int64 = 86400000

type Code string

func (e Code) Error() string { return string(e) }

const (
	Invalid         Code = "INVALID_ARGUMENT"
	Protocol        Code = "PROTOCOL_ERROR"
	Overflow        Code = "NUMERIC_OVERFLOW"
	Stale           Code = "STALE_CHECKPOINT"
	Incompatible    Code = "INCOMPATIBLE_VERSION"
	Busy            Code = "BUSY"
	Denied          Code = "SOURCE_DENIED"
	Untrusted       Code = "UNTRUSTED_PLUGIN"
	Config          Code = "CONFIG_INVALID"
	Storage         Code = "STORAGE_ERROR"
	Conflict        Code = "EVENT_CONFLICT"
	BindingConflict Code = "BINDING_CONFLICT"
	Internal        Code = "INTERNAL"
	Partial         Code = "PARTIAL_SCAN"
)

func Hash(b []byte) string       { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func Key(parts ...string) string { v, _ := json.Marshal(parts); return Hash(v) }
func Ptr[T any](v T) *T          { return &v }

var digest = regexp.MustCompile("^[0-9a-f]{64}$")
var model = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._/:+@-]{0,95}$")
var agent = regexp.MustCompile("^(builtin[.][a-z][a-z0-9-]{0,30}|custom[.][a-z][a-z0-9-]{0,30}[.][a-z][a-z0-9-]{0,30})$")

func Digest(s string) bool  { return digest.MatchString(s) }
func AgentID(s string) bool { return agent.MatchString(s) }
func Model(s string) bool {
	if !model.MatchString(s) || strings.Contains(s, "..") || strings.Contains(s, ":/") || strings.Contains(s, "//") {
		return false
	}
	for _, p := range []string{"sk-", "sk_", "ghp_", "github_pat_", "akia", "bearer", "xoxb-", "eyjh"} {
		if strings.HasPrefix(strings.ToLower(s), p) {
			return false
		}
	}
	return true
}

type Descriptor struct {
	ID       string `json:"agent_id"`
	Version  string `json:"version"`
	Identity int    `json:"identity_version"`
	State    int    `json:"state_version"`
	// 仅内置来源可声明布局相同的旧游标版本。只更新采集范围，不变更事实身份。
	CompatibleState int `json:"-"`
}

func (d Descriptor) Origin() string { o, _, _ := strings.Cut(d.ID, "."); return o }

type Root struct {
	ID   string `json:"id" toml:"id"`
	Path string `json:"path" toml:"path"`
}
type Source struct {
	Key        string `json:"source_key"`
	Generation string `json:"generation"`
	Role       string `json:"role"`
}

func (s Source) Valid() bool {
	return Digest(s.Key) && Digest(s.Generation) && (s.Role == "latency" || s.Role == "usage")
}

type Cursor struct {
	Position string   `json:"position"`
	State    []string `json:"state"`
}

func decimal(s string) (int64, bool) {
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil && n >= 0 && strconv.FormatInt(n, 10) == s
}
func (c *Cursor) Offset() int64 {
	if c == nil {
		return 0
	}
	n, _ := decimal(c.Position)
	return n
}
func (c *Cursor) Valid() bool {
	if c == nil || c.State == nil || len(c.State) > 64 {
		return false
	}
	if _, ok := decimal(c.Position); !ok {
		return false
	}
	for _, s := range c.State {
		if _, ok := decimal(s); !ok && !Digest(s) {
			return false
		}
	}
	return true
}

type Checkpoint struct {
	Rev    int64   `json:"rev"`
	Cursor *Cursor `json:"cursor"`
}
type Event struct {
	Key        string  `json:"event_key"`
	Link       *string `json:"link_key"`
	At         int64   `json:"at_ms"`
	Project    *string `json:"project_key"`
	Model      *string `json:"model"`
	Input      *int64  `json:"input"`
	Read       *int64  `json:"cache_read"`
	Write      *int64  `json:"cache_write"`
	Output     *int64  `json:"output"`
	InputTotal *int64  `json:"input_total"`
}

func (e Event) Fact() string {
	b, _ := json.Marshal([]any{e.At, e.Project, e.Model, e.Link, e.Input, e.Read, e.Write, e.Output, e.InputTotal})
	return Hash(b)
}
func (e *Event) Normalize() (bool, error) {
	if !Digest(e.Key) || e.At < 0 || e.At > 253402300799999 || e.Project != nil && !Digest(*e.Project) || e.Link != nil && !Digest(*e.Link) || e.Model != nil && !Model(*e.Model) {
		return false, Protocol
	}
	var sum int64
	known := 0
	for i, v := range []*int64{e.Input, e.Read, e.Write, e.Output, e.InputTotal} {
		if v == nil {
			continue
		}
		if *v < 0 || *v > Max {
			return false, Protocol
		}
		if i < 3 {
			sum += *v
			known++
		}
	}
	if sum > Max {
		return false, Overflow
	}
	if e.InputTotal != nil && (sum > *e.InputTotal || known == 3 && sum != *e.InputTotal) {
		return false, Protocol
	}
	if known == 3 {
		e.InputTotal = &sum
	}
	if e.InputTotal != nil && e.Output != nil && *e.InputTotal+*e.Output > Max {
		return false, Overflow
	}
	return known > 0 || e.Output != nil || e.InputTotal != nil, nil
}

type Binding struct {
	Link string `json:"link_key"`
	MS   int64  `json:"latency_ms"`
}
type Diagnostic struct {
	Code  string `json:"code"`
	Count int64  `json:"count"`
}
type Batch struct {
	Checkpoint
	Events      []Event      `json:"events"`
	Bindings    []Binding    `json:"bindings"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

func (b *Batch) Normalize(role string, old Checkpoint) error {
	if b.Rev != old.Rev {
		return Stale
	}
	if b.Rev < 0 || b.Rev >= Max || !b.Cursor.Valid() || b.Cursor.Offset() <= old.Cursor.Offset() || len(b.Events) > 256 || len(b.Bindings) > 256 || len(b.Diagnostics) > 16 || role != "usage" && (role != "latency" || len(b.Events) > 0) {
		return Protocol
	}
	for _, d := range b.Diagnostics {
		switch d.Code {
		case "SKIPPED_METADATA", "PARTIAL_USAGE", "MALFORMED_RECORD", "RESET_BASELINE", "INHERITED_PREFIX", "UNKNOWN_MODEL", "AMBIGUOUS_ID":
		default:
			return Protocol
		}
		if d.Count <= 0 || d.Count > math.MaxInt32 {
			return Protocol
		}
	}
	for _, v := range b.Bindings {
		if !Digest(v.Link) || v.MS < 0 || v.MS > Max {
			return Protocol
		}
	}
	out := make([]Event, 0, len(b.Events))
	for _, v := range b.Events {
		ok, err := v.Normalize()
		if err != nil {
			return err
		}
		if ok {
			out = append(out, v)
		}
	}
	if n := len(b.Events) - len(out); n > 0 {
		b.Diagnostics = append(b.Diagnostics, Diagnostic{"PARTIAL_USAGE", int64(n)})
	}
	b.Events = out
	return nil
}

type Metric struct {
	Sum     *int64 `json:"sum"`
	Known   int64  `json:"known"`
	Quality string `json:"quality"`
}

func Measure(sum, known, n int64) Metric {
	if known == 0 {
		return Metric{Quality: "Unknown"}
	}
	q := "Partial"
	if known == n {
		q = "Complete"
	}
	return Metric{&sum, known, q}
}
