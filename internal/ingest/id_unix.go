//go:build !windows

package ingest

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"os"
	"strconv"
	"syscall"
)

func fileID(_ *os.File, st os.FileInfo) (string, error) {
	v := st.Sys().(*syscall.Stat_t)
	return core.Key(strconv.FormatUint(uint64(v.Dev), 10), strconv.FormatUint(v.Ino, 10)), nil
}
