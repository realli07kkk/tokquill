package protocol

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestContracts(t *testing.T) {
	for _, file := range []string{"success", "reject"} {
		b, err := os.ReadFile("../../testdata/" + file + ".ndjson")
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range bytes.Split(bytes.TrimSpace(b), []byte{10}) {
			f, e := DecodeFrame(line)
			if (e == nil) != (file == "success") {
				t.Fatalf("%s %d", file, i)
			}
			if f.Type == "batch" && e == nil && f.Cursor == nil {
				t.Fatal("missing projection")
			}
		}
	}
	b, err := os.ReadFile("../../testdata/manifest.example.json")
	if err != nil {
		t.Fatal(err)
	}
	if m, e := DecodeManifest(b); e != nil || m.ID != "custom.example.toy" {
		t.Fatal(e)
	}
	for _, s := range []string{`{"v":1,"type":"finish","\u0076":1}`, `{"v":1e0,"type":"finish"}`, `{"v":1,"type":"finish"}{}`, `{"v":1,"type":"resume","rev":1,"cursor":{"position":"9223372036854775808","state":[]}}`, strings.Repeat("[", 17) + strings.Repeat("]", 17), string([]byte{255}), strings.Repeat(" ", 1<<20)} {
		if _, e := DecodeFrame([]byte(s)); e == nil {
			t.Fatal("not rejected")
		}
	}
}

func TestManifestDirectory(t *testing.T) {
	b, err := os.ReadFile("../../testdata/manifest.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "default_dir")
	legacy, _ := json.Marshal(m)
	if _, err := DecodeManifest(legacy); err == nil {
		t.Fatal("registered without directory")
	}
	if old, err := DecodeInstalledManifest(legacy); err != nil || old.DefaultDir != "" {
		t.Fatal("legacy metadata")
	}
	for _, v := range []any{nil, 42, "", ".", "..", "a/../b", "/root", "c:/root", `dir\logs`, "~/.example", "%APPDATA%/logs", "a//b", "name ", "x\ny"} {
		m["default_dir"] = v
		raw, _ := json.Marshal(m)
		if _, e := DecodeManifest(raw); e == nil {
			t.Fatal("invalid directory")
		}
		if _, e := DecodeInstalledManifest(raw); e == nil {
			t.Fatal("invalid installed directory")
		}
	}
	for _, dir := range []string{".example/sessions", "Library/Application Support/示例/logs", "AppData/Local/Example/logs"} {
		m["default_dir"] = dir
		raw, _ := json.Marshal(m)
		p, e := DecodeManifest(raw)
		if e != nil || p.DefaultDir != dir {
			t.Fatal("valid directory")
		}
	}
}
