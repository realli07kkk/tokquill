// 独立协议示例。两个合成文件只追加，代际固定，不适用于轮转的真实日志。
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

type object map[string]any

const id = "custom.example.toy"

type reply struct {
	V      int
	Type   string
	Agent  string `json:"agent_id"`
	Root   string
	Rev    int64
	Cursor *struct {
		Position string
		State    []string
	}
}
type pipe struct {
	in  *bufio.Scanner
	out *json.Encoder
}

func (p pipe) send(kind string, data object) bool {
	data["v"] = 1
	data["type"] = kind
	return p.out.Encode(data) == nil
}
func (p pipe) next(kind string) (reply, bool) {
	var r reply
	return r, p.in.Scan() && json.Unmarshal(p.in.Bytes(), &r) == nil && r.V == 1 && r.Type == kind
}
func digest(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v))) }
func (p pipe) source(root *os.Root, name, role string) bool {
	st, e := root.Lstat(name)
	if e != nil || !st.Mode().IsRegular() {
		return false
	}
	f, e := root.Open(name)
	if e != nil {
		return false
	}
	defer f.Close()
	if !p.send("source", object{"source_key": digest("source/" + name), "generation": digest("immutable/" + name), "role": role}) {
		return false
	}
	r, ok := p.next("resume")
	if !ok {
		return false
	}
	var at int64
	if r.Cursor != nil {
		at, e = strconv.ParseInt(r.Cursor.Position, 10, 64)
		if e != nil || at < 0 || at > st.Size() || len(r.Cursor.State) != 0 {
			return false
		}
	}
	rd := bufio.NewReaderSize(io.NewSectionReader(f, at, st.Size()-at), 65536)
	for {
		b, e := rd.ReadSlice(10)
		if e == io.EOF {
			return true
		}
		if e != nil {
			return false
		}
		var v struct {
			ID          string
			At, MS, Out *int64
		}
		if json.Unmarshal(b, &v) != nil || v.ID == "" {
			return false
		}
		at += int64(len(b))
		link := digest("link/" + v.ID)
		events, bindings := []object{}, []object{}
		if role == "usage" {
			if v.At == nil || v.Out == nil {
				return false
			}
			events = append(events, object{"event_key": digest("event/" + v.ID), "link_key": link, "at_ms": v.At, "project_key": nil, "model": "toy-1", "input": nil, "cache_read": 0, "cache_write": nil, "output": v.Out, "input_total": nil})
		} else {
			if v.MS == nil {
				return false
			}
			bindings = append(bindings, object{"link_key": link, "latency_ms": v.MS})
		}
		if !p.send("batch", object{"rev": r.Rev, "cursor": object{"position": strconv.FormatInt(at, 10), "state": []string{}}, "events": events, "bindings": bindings, "diagnostics": []object{}}) {
			return false
		}
		ack, ok := p.next("commit")
		if !ok || ack.Rev != r.Rev+1 {
			return false
		}
		r = ack
	}
}
func run(p pipe) bool {
	r, ok := p.next("start")
	if !ok || r.Agent != id || !filepath.IsAbs(r.Root) {
		return false
	}
	if !p.send("ready", object{"agent_id": id, "version": "1.0.0", "identity_version": 1, "state_version": 1}) {
		return false
	}
	root, e := os.OpenRoot(r.Root)
	if e != nil {
		return false
	}
	defer root.Close()
	return p.source(root, "times.toy", "latency") && p.send("end_source", object{}) && p.source(root, "counts.toy", "usage") && p.send("end_source", object{}) && p.send("finish", object{})
}
func main() {
	p := pipe{bufio.NewScanner(os.Stdin), json.NewEncoder(os.Stdout)}
	p.in.Buffer(nil, 1<<20)
	if !run(p) {
		p.send("error", object{"code": "BAD_FORMAT"})
		os.Exit(1)
	}
}
