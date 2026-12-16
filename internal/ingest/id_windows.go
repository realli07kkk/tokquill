package ingest

import (
	"fmt"
	"github.com/realli07kkk/tokquill/internal/core"
	"golang.org/x/sys/windows"
	"os"
)

func fileID(f *os.File, _ os.FileInfo) (string, error) {
	var v windows.ByHandleFileInformation
	if e := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &v); e != nil {
		return "", e
	}
	return core.Key(fmt.Sprint(v.VolumeSerialNumber), fmt.Sprint(v.FileIndexHigh), fmt.Sprint(v.FileIndexLow)), nil
}
