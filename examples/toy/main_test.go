package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExchange(t *testing.T) {
	raw, e := os.ReadFile("../../testdata/success.ndjson")
	if e != nil {
		t.Fatal(e)
	}
	var in, want, out bytes.Buffer
	root, _ := filepath.Abs("../../testdata/input")
	for b := range bytes.Lines(raw) {
		var m object
		json.Unmarshal(b, &m)
		switch m["type"] {
		case "start":
			m["root"] = root
			json.NewEncoder(&in).Encode(m)
		case "resume", "commit":
			in.Write(b)
		default:
			want.Write(b)
		}
	}
	if !run(pipe{bufio.NewScanner(&in), json.NewEncoder(&out)}) {
		t.Fatal("interaction")
	}
	a, b := json.NewDecoder(&want), json.NewDecoder(&out)
	for a.More() {
		var x, y object
		if a.Decode(&x) != nil || b.Decode(&y) != nil || !reflect.DeepEqual(x, y) {
			t.Fatal("frame")
		}
	}
	if b.More() {
		t.Fatal("trailing frame")
	}
}
