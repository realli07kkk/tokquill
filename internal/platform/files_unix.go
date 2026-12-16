//go:build !windows

package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func IsLink(s os.FileInfo) bool { return s.Mode()&os.ModeSymlink != 0 }
func replace(from, to string) error {
	if e := os.Rename(from, to); e != nil {
		return e
	}
	f, e := os.Open(filepath.Dir(to))
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func Signature(path string) string {
	if runtime.GOOS != "darwin" {
		return "unchecked"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", path)
	cmd.Env = []string{}
	if cmd.Run() == nil {
		return "intact"
	}
	return "unverified"
}
