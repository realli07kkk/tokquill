package platform

import (
	"errors"
	"github.com/gofrs/flock"
	"github.com/realli07kkk/tokquill/internal/core"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func Paths(work string) (string, string, error) {
	base, e := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		base = os.Getenv("LOCALAPPDATA")
	}
	if e != nil || base == "" {
		return "", "", core.Config
	}
	if work == "" {
		work = os.Getenv("TOKQUILL_DATA_DIR")
	}
	if work == "" {
		work = filepath.Join(base, "TokQuill")
	}
	work, e = filepath.Abs(work)
	if e != nil || Remote(work) {
		return "", "", core.Config
	}
	work = Canonical(work)
	host := Canonical(filepath.Join(base, "TokQuillHost"))
	if Within(host, work) || Within(work, host) {
		return "", "", core.Config
	}
	return work, host, nil
}
func Remote(p string) bool { return strings.HasPrefix(filepath.ToSlash(p), "//") }
func Canonical(path string) string {
	p := filepath.Clean(path)
	if s, e := filepath.EvalSymlinks(p); e == nil {
		return s
	}
	if parent := filepath.Dir(p); parent != p {
		return filepath.Join(Canonical(parent), filepath.Base(p))
	}
	return p
}
func Within(a, b string) bool {
	a = strings.ToLower(filepath.Clean(a))
	b = strings.ToLower(filepath.Clean(b))
	r, e := filepath.Rel(a, b)
	return e == nil && (r == "." || filepath.IsLocal(r))
}
func Regular(path string, dir bool) bool {
	s, e := os.Lstat(path)
	return e == nil && !IsLink(s) && ((dir && s.IsDir()) || (!dir && s.Mode().IsRegular()))
}
func Lock(dir, name string) (*flock.Flock, error) {
	if os.MkdirAll(dir, 0700) != nil {
		return nil, core.Config
	}
	path := filepath.Join(dir, name+".lock")
	if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) && !Regular(path, false) {
		return nil, core.Config
	}
	l := flock.New(path, flock.SetPermissions(0600))
	ok, e := l.TryLock()
	if e != nil || !ok {
		return nil, core.Busy
	}
	return l, nil
}
func Read(path string, max int64) ([]byte, error) {
	if _, e := os.Lstat(path); errors.Is(e, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if !Regular(path, false) {
		return nil, core.Config
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, core.Config
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, max+1))
	if e != nil || int64(len(b)) > max {
		return nil, core.Config
	}
	return b, nil
}
func Save(path string, b []byte) error {
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, ".update-*")
	if e != nil {
		return core.Config
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); err != nil || e != nil {
		return core.Config
	}
	if replace(f.Name(), path) != nil {
		return core.Config
	}
	return nil
}
