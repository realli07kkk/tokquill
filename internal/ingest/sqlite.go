package ingest

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	_ "modernc.org/sqlite"
	"modernc.org/sqlite/vfs"
)

// virtualDB 只暴露已打开的主库和可选 WAL。SQLite 无法访问源目录、创建
// 共享内存文件或回滚日志。每次打开使用独立读位置，并固定可见长度。
type virtualDB map[string]section
type section struct {
	f    *os.File
	info fs.FileInfo
}
type virtualFile struct {
	*io.SectionReader
	info fs.FileInfo
}

func (f virtualFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (virtualFile) Close() error                 { return nil }
func (db virtualDB) Open(name string) (fs.File, error) {
	part, ok := db[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return virtualFile{io.NewSectionReader(part.f, 0, part.info.Size()), part.info}, nil
}

// SQLite 在只读 VFS 中读取已提交记录。使用私有 WAL 索引，不复制会话库，
// 不读取 -shm。若读取中途主库或 WAL 被换代，未确认的批次留到下一次扫描。
func SQLite(ctx context.Context, file File, sink agent.Sink, query func(context.Context, *sql.DB, Emit) error) error {
	name := filepath.FromSlash(file.Path)
	info, err := file.Stat()
	if err != nil || info.Size() < 100 {
		return core.Code("BAD_FORMAT")
	}
	files := virtualDB{"source": {file.File, info}}
	wal, err := file.Root.Lstat(name + "-wal")
	if err == nil {
		if platform.IsLink(wal) || !wal.Mode().IsRegular() {
			return core.Denied
		}
		f, err := file.Root.Open(name + "-wal")
		if err != nil {
			return core.Denied
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !os.SameFile(wal, st) {
			return core.Denied
		}
		files["source-wal"] = section{f, st}
	} else if !errors.Is(err, os.ErrNotExist) {
		return core.Denied
	}
	stable := func() bool {
		// 可能正在回滚的事务不能当作干净的主库处理。
		j, err := file.Root.Lstat(name + "-journal")
		if !errors.Is(err, os.ErrNotExist) && (err != nil || !j.Mode().IsRegular() || platform.IsLink(j) || j.Size() != 0) {
			return false
		}
		for _, suffix := range []string{"", "-wal"} {
			st, err := file.Root.Lstat(name + suffix)
			part, ok := files["source"+suffix]
			if !ok {
				return errors.Is(err, os.ErrNotExist)
			}
			if err != nil || !os.SameFile(part.info, st) || st.Size() != part.info.Size() || !st.ModTime().Equal(part.info.ModTime()) {
				return false
			}
		}
		return true
	}
	if !stable() {
		return core.Code("SOURCE_CHANGED")
	}
	stamp, err := fingerprint(file.File, info)
	if err != nil {
		return err
	}
	_, hasWAL := files["source-wal"]
	if hasWAL {
		part := files["source-wal"]
		w, err := fingerprint(part.f, part.info)
		if err != nil {
			return err
		}
		stamp = core.Key(stamp, w)
	}
	return Snapshot(ctx, sink, file.Source, stamp, stable, func(emit Emit) error {
		return openVirtualSQLite(ctx, files, hasWAL, func(ctx context.Context, db *sql.DB) error {
			return query(ctx, db, emit)
		})
	})
}

func openVirtualSQLite(ctx context.Context, files virtualDB, hasWAL bool, query func(context.Context, *sql.DB) error) error {
	vname, v, err := vfs.New(files)
	if err != nil {
		return core.Internal
	}
	defer v.Close()
	// EXCLUSIVE 只作用于本次私有 VFS，让 SQLite 在内存重建 WAL 索引。
	// 无 WAL 时用 immutable，避免引擎尝试为已关闭的 WAL 模式库新建日志。
	mode := "immutable=1"
	if hasWAL {
		mode = "_pragma=locking_mode(EXCLUSIVE)"
	}
	db, err := sql.Open("sqlite", "file:source?vfs="+vname+"&mode=ro&"+mode+"&_pragma=query_only(1)&_pragma=trusted_schema(0)&_pragma=temp_store(MEMORY)")
	if err != nil {
		return core.Denied
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	return query(ctx, db)
}

// ReadSQLite 以同一只读私有 VFS 打开来源数据库，供桌面本地项目目录映射使用，不写来源目录或工作区。
func ReadSQLite(ctx context.Context, file File, query func(context.Context, *sql.DB) error) error {
	name := filepath.FromSlash(file.Path)
	info, err := file.Stat()
	if err != nil || info.Size() < 100 {
		return core.Code("BAD_FORMAT")
	}
	files := virtualDB{"source": {file.File, info}}
	wal, err := file.Root.Lstat(name + "-wal")
	if err == nil {
		if platform.IsLink(wal) || !wal.Mode().IsRegular() {
			return core.Denied
		}
		f, err := file.Root.Open(name + "-wal")
		if err != nil {
			return core.Denied
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !os.SameFile(wal, st) {
			return core.Denied
		}
		files["source-wal"] = section{f, st}
	} else if !errors.Is(err, os.ErrNotExist) {
		return core.Denied
	}
	j, err := file.Root.Lstat(name + "-journal")
	if !errors.Is(err, os.ErrNotExist) && (err != nil || !j.Mode().IsRegular() || platform.IsLink(j) || j.Size() != 0) {
		return core.Code("SOURCE_CHANGED")
	}
	_, hasWAL := files["source-wal"]
	return openVirtualSQLite(ctx, files, hasWAL, query)
}
