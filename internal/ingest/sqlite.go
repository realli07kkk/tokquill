package ingest

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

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
	walPart, hasWAL := files["source-wal"]
	cache := statCacheFrom(ctx)
	stampMeta := FileStamp{Size: info.Size(), ModTimeNs: info.ModTime().UnixNano(), HasWAL: hasWAL}
	if hasWAL {
		stampMeta.WALSize = walPart.info.Size()
		stampMeta.WALModTimeNs = walPart.info.ModTime().UnixNano()
	}
	if cache != nil && cache.Match(file.Source, stampMeta, time.Now()) {
		if t, ok := sink.(Toucher); ok {
			t.Touch(file.Source)
		}
		return nil
	}
	stamp, err := fingerprint(file.File, info)
	if err != nil {
		return err
	}
	if hasWAL {
		w, err := fingerprint(walPart.f, walPart.info)
		if err != nil {
			return err
		}
		stamp = core.Key(stamp, w)
	}
	// 在 Snapshot 前缀不匹配重试时复用已打开的私有 VFS 与 WAL 索引，避免重复重建。
	var openedVFS io.Closer
	var openedDB *sql.DB
	defer func() {
		if openedDB != nil {
			openedDB.Close()
		}
		if openedVFS != nil {
			openedVFS.Close()
		}
	}()
	err = Snapshot(ctx, sink, file.Source, stamp, stable, func(emit Emit) error {
		if openedDB == nil {
			v, db, err := dialVirtualSQLite(files, hasWAL)
			if err != nil {
				return err
			}
			openedVFS = v
			openedDB = db
		}
		return query(ctx, openedDB, emit)
	})
	if cache != nil {
		if err == nil {
			cache.Record(file.Source, stampMeta)
		} else {
			cache.Delete(file.Source)
		}
	}
	return err
}

func dialVirtualSQLite(files virtualDB, hasWAL bool) (io.Closer, *sql.DB, error) {
	vname, v, err := vfs.New(files)
	if err != nil {
		return nil, nil, core.Internal
	}
	// EXCLUSIVE 只作用于本次私有 VFS，让 SQLite 在内存重建 WAL 索引。
	// 无 WAL 时用 immutable，避免引擎尝试为已关闭的 WAL 模式库新建日志。
	mode := "immutable=1"
	if hasWAL {
		mode = "_pragma=locking_mode(EXCLUSIVE)"
	}
	db, err := sql.Open("sqlite", "file:source?vfs="+vname+"&mode=ro&"+mode+"&_pragma=query_only(1)&_pragma=trusted_schema(0)&_pragma=temp_store(MEMORY)")
	if err != nil {
		v.Close()
		return nil, nil, core.Denied
	}
	db.SetMaxOpenConns(1)
	return v, db, nil
}

func openVirtualSQLite(ctx context.Context, files virtualDB, hasWAL bool, query func(context.Context, *sql.DB) error) error {
	v, db, err := dialVirtualSQLite(files, hasWAL)
	if err != nil {
		return err
	}
	defer v.Close()
	defer db.Close()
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
