package agent

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

// 默认以用户主目录为基准，声明统一使用 /。仅内置来源可选择 Windows
// 漫游配置目录或通过环境变量替换第一级目录。
type Directories struct {
	Darwin, Windows string
	BaseEnv         string
	WindowsRoaming  bool
}

func ValidDirectory(dir string) bool {
	if !fs.ValidPath(dir) || dir == "." || len(dir) > 240 || strings.ContainsAny(dir, "\\:<>\"|?*$%~") || strings.IndexFunc(dir, unicode.IsControl) >= 0 {
		return false
	}
	for part := range strings.SplitSeq(dir, "/") {
		if strings.TrimSpace(part) != part || strings.HasSuffix(part, ".") {
			return false
		}
	}
	return true
}

func (d Directories) valid() bool {
	return ValidDirectory(d.Darwin) && ValidDirectory(d.Windows) &&
		(d.BaseEnv == "" || strings.Contains(d.Darwin, "/") && strings.Contains(d.Windows, "/"))
}

func (d Directories) relative(goos string) string {
	switch goos {
	case "darwin":
		return d.Darwin
	case "windows":
		return d.Windows
	}
	return ""
}

// Resolve 只拼接路径。不存在或无法访问的目录留到用户明确授权时检查。
func (d Directories) Resolve() string {
	return d.resolve(runtime.GOOS)
}

func (d Directories) resolve(goos string) string {
	dir := d.relative(goos)
	if !ValidDirectory(dir) {
		return ""
	}
	base, _ := os.UserHomeDir()
	if goos == "windows" && d.WindowsRoaming {
		if roaming := os.Getenv("APPDATA"); roaming != "" {
			base = roaming
		} else {
			base = filepath.Join(base, "AppData", "Roaming")
		}
	}
	if d.BaseEnv != "" {
		if override := os.Getenv(d.BaseEnv); override != "" {
			base = override
			_, dir, _ = strings.Cut(dir, "/")
		}
	}
	return localDirectory(base, dir)
}

// HomeDirectory 只接受插件声明的相对子目录，不从插件读取环境变量名。
func HomeDirectory(dir string) string {
	home, _ := os.UserHomeDir()
	if !ValidDirectory(dir) {
		return ""
	}
	return localDirectory(home, dir)
}

func localDirectory(base, dir string) string {
	if !filepath.IsAbs(base) || strings.HasPrefix(filepath.ToSlash(base), "//") || strings.ContainsAny(base, "\x00\r\n") {
		return ""
	}
	local, err := filepath.Localize(dir)
	if err != nil {
		return ""
	}
	return filepath.Join(base, local)
}
