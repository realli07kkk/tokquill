package ingest

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
)

// Selector 在打开文件或进入子目录前筛选相对路径。分隔符一律为 /。
type Selector func(root *os.Root, path string, dir bool) (bool, error)

// File 仅在回调期间有效。Path 只供本地筛选，游标仅使用 Source 的摘要。
type File struct {
	*os.File
	Root    *os.Root
	Path    string
	Size    int64
	ModTime int64
	Source  core.Source
}

// Walk 只读打开授权目录下的普通文件，跳过链接及同一文件的其他硬链接。
func Walk(ctx context.Context, r core.Root, selectFile Selector, visit func(File) error) error {
	root, e := os.OpenRoot(r.Path)
	if e != nil {
		return core.Denied
	}
	defer root.Close()
	seen := map[string]bool{}
	var partial error
	e = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			partial = core.Denied
			return nil
		}
		st, e := entry.Info()
		if e != nil {
			partial = core.Denied
			return nil
		}
		if platform.IsLink(st) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if path == "." {
			return nil
		}
		selected, e := selectFile(root, path, st.IsDir())
		if e != nil {
			partial = e
		}
		if !selected || e != nil {
			if st.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !st.Mode().IsRegular() {
			return nil
		}
		f, e := root.Open(filepath.FromSlash(path))
		if e != nil {
			partial = core.Denied
			return nil
		}
		defer f.Close()
		info, e := f.Stat()
		if e != nil || !os.SameFile(info, st) || !info.Mode().IsRegular() {
			partial = core.Denied
			return nil
		}
		identity, e := fileID(f, info)
		if e != nil {
			partial = core.Denied
			return nil
		}
		if seen[identity] {
			return nil
		}
		seen[identity] = true
		e = visit(File{File: f, Root: root, Path: path, Size: info.Size(), ModTime: info.ModTime().UnixNano(),
			Source: core.Source{Key: core.Key(path), Generation: identity, Role: "usage"}})
		switch e {
		case core.Code("BAD_FORMAT"), core.Code("UNSUPPORTED_SOURCE"), core.Code("RESOURCE_LIMIT"), core.Denied, core.Code("AMBIGUOUS_ID"), core.Code("SOURCE_CHANGED"):
			partial = e
			return nil
		}
		return e
	})
	if e != nil {
		return e
	}
	return partial
}
