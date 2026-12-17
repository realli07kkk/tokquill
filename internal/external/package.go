package external

import (
	"crypto/sha256"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"github.com/realli07kkk/tokquill/internal/protocol"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Package struct {
	protocol.Manifest
	Fingerprint string `json:"fingerprint"`
	Signature   string `json:"signature"`
	path        string
	raw         []byte
}

func (p Package) Descriptor() core.Descriptor { return p.Manifest.Descriptor }
func native(path string) bool {
	if runtime.GOOS == "windows" {
		p, e := pe.Open(path)
		if e != nil {
			return false
		}
		defer p.Close()
		h, ok := p.OptionalHeader.(*pe.OptionalHeader64)
		return ok && h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_CUI && p.Characteristics&pe.IMAGE_FILE_DLL == 0 && (runtime.GOARCH == "arm64" && p.Machine == pe.IMAGE_FILE_MACHINE_ARM64 || runtime.GOARCH == "amd64" && p.Machine == pe.IMAGE_FILE_MACHINE_AMD64)
	}
	p, e := macho.Open(path)
	if e != nil {
		return false
	}
	defer p.Close()
	return p.Type == macho.TypeExec && (runtime.GOARCH == "arm64" && p.Cpu == macho.CpuArm64 || runtime.GOARCH == "amd64" && p.Cpu == macho.CpuAmd64)
}
func Inspect(dir string) (Package, error) {
	return inspect(dir, protocol.DecodeManifest)
}

func inspect(dir string, decode func([]byte) (protocol.Manifest, error)) (p Package, err error) {
	defer func() {
		if recover() != nil {
			p = Package{}
			err = core.Untrusted
		}
	}()
	if dir == "" || platform.Remote(dir) {
		return p, core.Invalid
	}
	dir, e := filepath.Abs(dir)
	if e != nil || !platform.Regular(dir, true) {
		return p, core.Untrusted
	}
	dir = platform.Canonical(dir)
	items, e := os.ReadDir(dir)
	if e != nil || len(items) != 2 {
		return p, core.Untrusted
	}
	raw, e := platform.Read(filepath.Join(dir, "plugin.json"), 16384)
	if e != nil {
		return p, core.Untrusted
	}
	m, e := decode(raw)
	if e != nil || m.Platform != runtime.GOOS+"-"+runtime.GOARCH || strings.HasSuffix(m.Entry, ".exe") != (runtime.GOOS == "windows") || !filepath.IsLocal(m.Entry) {
		return p, core.Untrusted
	}
	path := filepath.Join(dir, m.Entry)
	if !platform.Regular(path, false) {
		return p, core.Untrusted
	}
	st, e := os.Stat(path)
	if e != nil || runtime.GOOS != "windows" && st.Mode().Perm()&0111 == 0 || !native(path) {
		return p, core.Untrusted
	}
	f, e := os.Open(path)
	if e != nil {
		return p, core.Untrusted
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil || hex.EncodeToString(h.Sum(nil)) != m.SHA {
		return p, core.Untrusted
	}
	fp := core.Hash(append(append(raw, 0), h.Sum(nil)...))
	return Package{m, fp, platform.Signature(path), path, raw}, nil
}
func Installed(host, id, fp string) (Package, error) {
	if !core.AgentID(id) || !strings.HasPrefix(id, "custom.") || !core.Digest(fp) {
		return Package{}, core.Untrusted
	}
	dir := filepath.Join(host, "plugins", id, fp)
	if platform.Canonical(dir) != dir {
		return Package{}, core.Untrusted
	}
	p, e := inspect(dir, protocol.DecodeInstalledManifest)
	if e != nil || p.ID != id || p.Fingerprint != fp {
		return Package{}, core.Untrusted
	}
	return p, nil
}

// Prepared 加载已安装插件的清单与路径，把二进制摘要和签名核验留给 Scan 执行前一次性完成，避免重复启动 codesign。
func Prepared(host, id, fp string) (Package, error) {
	if !core.AgentID(id) || !strings.HasPrefix(id, "custom.") || !core.Digest(fp) {
		return Package{}, core.Untrusted
	}
	dir := filepath.Join(host, "plugins", id, fp)
	if platform.Canonical(dir) != dir {
		return Package{}, core.Untrusted
	}
	m, ok := Metadata(host, id, fp)
	if !ok || !filepath.IsLocal(m.Entry) {
		return Package{}, core.Untrusted
	}
	return Package{Manifest: m, Fingerprint: fp, path: filepath.Join(dir, m.Entry)}, nil
}
func Install(host, dir, fp string) (Package, error) {
	p, e := Inspect(dir)
	if e != nil || fp != p.Fingerprint {
		return Package{}, core.Untrusted
	}
	parent := filepath.Join(host, "plugins", p.ID)
	if platform.Canonical(parent) != parent || os.MkdirAll(parent, 0700) != nil {
		return Package{}, core.Config
	}
	if q, e := Installed(host, p.ID, fp); e == nil {
		return q, nil
	}
	tmp, e := os.MkdirTemp(parent, ".install-")
	if e != nil {
		return Package{}, core.Config
	}
	defer os.RemoveAll(tmp)
	if os.WriteFile(filepath.Join(tmp, "plugin.json"), p.raw, 0600) != nil {
		return Package{}, core.Config
	}
	in, e := os.Open(p.path)
	if e != nil {
		return Package{}, core.Untrusted
	}
	defer in.Close()
	out, e := os.OpenFile(filepath.Join(tmp, p.Entry), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if e != nil {
		return Package{}, core.Config
	}
	_, e = io.Copy(out, in)
	if e == nil {
		e = out.Sync()
	}
	if out.Close() != nil || e != nil {
		return Package{}, core.Config
	}
	q, e := Inspect(tmp)
	if e != nil || q.Fingerprint != fp || q.Signature != p.Signature {
		return Package{}, core.Untrusted
	}
	if os.Rename(tmp, filepath.Join(parent, fp)) != nil {
		return Package{}, core.Config
	}
	return Installed(host, p.ID, fp)
}

// Metadata 只用于列出登记的清单。每次执行前仍须完整复核二进制。
func Metadata(host, id, fp string) (protocol.Manifest, bool) {
	path := filepath.Join(host, "plugins", id, fp, "plugin.json")
	b, e := platform.Read(path, 16384)
	if e != nil {
		return protocol.Manifest{}, false
	}
	m, e := protocol.DecodeInstalledManifest(b)
	if e != nil || m.ID != id || m.Platform != runtime.GOOS+"-"+runtime.GOARCH {
		return protocol.Manifest{}, false
	}
	// 即使只读取展示信息，也不接受清单中被替换的默认目录。
	digest, e := hex.DecodeString(m.SHA)
	return m, e == nil && core.Hash(append(append(b, 0), digest...)) == fp
}
