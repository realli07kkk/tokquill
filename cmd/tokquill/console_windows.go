// 锁定 Windows GUI 子系统的 CLI 输出和离线 WebView2 预检。
package main

import (
	"github.com/realli07kkk/tokquill/internal/core"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
)

func init() {
	if len(os.Args) > 1 {
		_, out := os.Stdout.Stat()
		_, errout := os.Stderr.Stat()
		if out != nil || errout != nil {
			attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
			if ok, _, _ := attach.Call(0xffffffff); ok != 0 {
				if out != nil {
					if f, e := os.OpenFile("CONOUT$", os.O_WRONLY, 0); e == nil {
						os.Stdout = f
					}
				}
				if errout != nil {
					if f, e := os.OpenFile("CONOUT$", os.O_WRONLY, 0); e == nil {
						os.Stderr = f
					}
				}
			}
		}
	}
	checkDesktop = func() error {
		const path = `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
		for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			flags := uint32(registry.QUERY_VALUE)
			if root == registry.LOCAL_MACHINE {
				flags |= registry.WOW64_32KEY
			}
			k, e := registry.OpenKey(root, path, flags)
			if e != nil {
				continue
			}
			v, _, e := k.GetStringValue("pv")
			k.Close()
			if e == nil && v != "" && v != "0.0.0.0" {
				return nil
			}
		}
		msg, _ := windows.UTF16PtrFromString("未检测到 WebView2 运行时。请使用离线安装包安装后重试。")
		title, _ := windows.UTF16PtrFromString("TokQuill")
		windows.MessageBox(0, msg, title, windows.MB_ICONERROR|windows.MB_OK)
		return core.Code("WEBVIEW2_MISSING")
	}
}
