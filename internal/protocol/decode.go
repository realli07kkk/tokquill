// Package protocol 在本地嵌入并编译协议，禁止加载外部引用。
package protocol

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

//go:embed manifest.schema.json
var manifestData []byte

//go:embed message.schema.json
var messageData []byte

type offline struct{}

func (offline) Load(string) (any, error) { return nil, core.Protocol }
func compile(raw []byte, optional string) *jsonschema.Schema {
	c := jsonschema.NewCompiler()
	c.UseLoader(offline{})
	var doc map[string]any
	const uri = "urn:tokquill:contract"
	if json.Unmarshal(raw, &doc) != nil {
		panic("invalid embedded contract")
	}
	if optional != "" {
		doc["required"] = slices.DeleteFunc(doc["required"].([]any), func(v any) bool { return v == optional })
	}
	if c.AddResource(uri, doc) != nil {
		panic("invalid embedded contract")
	}
	return c.MustCompile(uri)
}

var manifest = compile(manifestData, "")
var installedManifest = compile(manifestData, "default_dir")
var message = compile(messageData, "")

type Manifest struct {
	core.Descriptor
	Name       string `json:"display_name"`
	DefaultDir string `json:"default_dir,omitempty"`
	Platform   string `json:"platform"`
	Entry      string `json:"entry"`
	SHA        string `json:"entry_sha256"`
}
type Frame struct {
	Type string `json:"type"`
	Code string `json:"code"`
	core.Descriptor
	core.Source
	core.Batch
}

func DecodeManifest(raw []byte) (Manifest, error) {
	return decodeManifest(raw, manifest)
}

// 仅对已受信的旧副本兼容缺少 default_dir 的清单，不能用于新注册。
func DecodeInstalledManifest(raw []byte) (Manifest, error) {
	return decodeManifest(raw, installedManifest)
}

func decodeManifest(raw []byte, schema *jsonschema.Schema) (Manifest, error) {
	var m Manifest
	if err := decode(raw, 16384, schema, &m); err != nil {
		return Manifest{}, err
	}
	if m.DefaultDir != "" && !agent.ValidDirectory(m.DefaultDir) {
		return Manifest{}, core.Protocol
	}
	return m, nil
}
func DecodeFrame(raw []byte) (f Frame, err error) {
	err = decode(raw, (1<<20)-1, message, &f)
	if err == nil && f.Cursor != nil && !f.Cursor.Valid() {
		err = core.Protocol
	}
	return
}
func decode(raw []byte, max int, s *jsonschema.Schema, out any) error {
	if len(raw) > max || !utf8.Valid(raw) {
		return core.Protocol
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !item(d, 0) {
		return core.Protocol
	}
	if _, err := d.Token(); err != io.EOF {
		return core.Protocol
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if d.Decode(&value) != nil || s.Validate(value) != nil || json.Unmarshal(raw, out) != nil {
		return core.Protocol
	}
	return nil
}

// Schema 不保留数字词法，普通解码还会覆盖同名字段。
func item(d *json.Decoder, depth int) bool {
	t, err := d.Token()
	if err != nil {
		return false
	}
	switch x := t.(type) {
	case json.Number:
		return len(x) <= 16 && !strings.ContainsAny(string(x), ".eE-")
	case json.Delim:
		if depth >= 16 {
			return false
		}
		seen := map[string]bool{}
		for d.More() {
			if x == '{' {
				k, e := d.Token()
				key, ok := k.(string)
				if e != nil || !ok || seen[key] {
					return false
				}
				seen[key] = true
			}
			if !item(d, depth+1) {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	return true
}
