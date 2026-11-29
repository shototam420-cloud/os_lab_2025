//go:build linux

package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"labstorage/internal/store"
)

type inode struct {
	fs.Inode
	db   *store.Store
	name string
}

func status(e error) syscall.Errno {
	if e == nil {
		return 0
	}
	var errno syscall.Errno
	if errors.As(e, &errno) {
		return errno
	}
	var dbError interface{ Code() int }
	if errors.As(e, &dbError) {
		switch dbError.Code() & 255 {
		case 5, 6:
			return syscall.EBUSY
		case 13:
			return syscall.ENOSPC
		}
	}
	log.Print(e)
	return syscall.EIO
}
func kind(n store.Node) uint32 {
	if n.Kind == "dir" {
		return syscall.S_IFDIR
	}
	return syscall.S_IFREG
}
func attr(n store.Node, a *fuse.Attr) {
	a.Ino = uint64(n.ID)
	a.Mode = kind(n) | n.Mode
	a.Size = uint64(n.Size)
	a.Mtime = uint64(n.Modified)
	a.Atime = a.Mtime
	a.Ctime = uint64(n.Created)
	a.Uid = uint32(os.Getuid())
	a.Gid = uint32(os.Getgid())
	a.Nlink = 1
	if n.Kind == "dir" {
		a.Nlink = 2
	}
	a.Blocks = (a.Size + 511) / 512
	a.Blksize = 4096
}
func (i *inode) child(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	p := path.Join(i.name, name)
	n, e := i.db.Stat(p)
	if e != nil {
		return nil, status(e)
	}
	attr(n, &out.Attr)
	return i.NewInode(ctx, &inode{db: i.db, name: p}, fs.StableAttr{Mode: kind(n), Ino: uint64(n.ID)}), 0
}
func (i *inode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	return i.child(ctx, name, out)
}
func (i *inode) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	n, e := i.db.Stat(i.name)
	if e == nil {
		attr(n, &out.Attr)
	}
	return status(e)
}
func (i *inode) Readdir(_ context.Context) (fs.DirStream, syscall.Errno) {
	names, e := i.db.List(i.name)
	if e != nil {
		return nil, status(e)
	}
	entries := make([]fuse.DirEntry, 0, len(names))
	for _, name := range names {
		entry := fuse.DirEntry{Name: name, Mode: syscall.S_IFDIR}
		if name != "." && name != ".." {
			n, e := i.db.Stat(path.Join(i.name, name))
			if e != nil {
				return nil, status(e)
			}
			entry.Mode, entry.Ino = kind(n), uint64(n.ID)
		}
		entries = append(entries, entry)
	}
	return fs.NewListDirStream(entries), 0
}
func (i *inode) Mkdir(ctx context.Context, name string, mode uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if e := i.db.Create(path.Join(i.name, name), "dir", mode); e != nil {
		return nil, status(e)
	}
	return i.child(ctx, name, out)
}
func (i *inode) Create(ctx context.Context, name string, _ uint32, mode uint32, out *fuse.EntryOut) (*fs.Inode, fs.FileHandle, uint32, syscall.Errno) {
	if e := i.db.Create(path.Join(i.name, name), "file", mode); e != nil {
		return nil, nil, 0, status(e)
	}
	child, e := i.child(ctx, name, out)
	return child, nil, fuse.FOPEN_DIRECT_IO, e
}
func (i *inode) Open(_ context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	e := i.db.CheckFile(i.name)
	if e == nil && flags&syscall.O_TRUNC != 0 {
		e = i.db.Truncate(i.name, 0)
	}
	// Direct I/O показывает результат SQLite без промежуточного кэша содержимого.
	return nil, fuse.FOPEN_DIRECT_IO, status(e)
}
func (i *inode) Read(_ context.Context, _ fs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	n, e := i.db.Read(i.name, off, dest)
	if e != nil {
		return nil, status(e)
	}
	return fuse.ReadResultData(dest[:n]), 0
}
func (i *inode) Write(_ context.Context, _ fs.FileHandle, data []byte, off int64) (uint32, syscall.Errno) {
	n, e := i.db.Write(i.name, off, data)
	return uint32(n), status(e)
}
func (i *inode) Setattr(ctx context.Context, f fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	if _, ok := in.GetMode(); ok {
		return syscall.EOPNOTSUPP
	}
	if _, ok := in.GetUID(); ok {
		return syscall.EOPNOTSUPP
	}
	if _, ok := in.GetGID(); ok {
		return syscall.EOPNOTSUPP
	}
	if size, ok := in.GetSize(); ok {
		if size > store.MaxSize {
			return syscall.EFBIG
		}
		if e := i.db.Truncate(i.name, int64(size)); e != nil {
			return status(e)
		}
	}
	if m, ok := in.GetMTime(); ok {
		if e := i.db.SetMtime(i.name, m.Unix()); e != nil {
			return status(e)
		}
	}
	return i.Getattr(ctx, f, out)
}
func (i *inode) Unlink(_ context.Context, name string) syscall.Errno {
	return status(i.db.Remove(path.Join(i.name, name), false))
}
func (i *inode) Rmdir(_ context.Context, name string) syscall.Errno {
	return status(i.db.Remove(path.Join(i.name, name), true))
}

func run() error {
	db := flag.String("db", "/data/sqlitefs.db", "SQLite database outside the mount")
	flag.Bool("f", true, "run in foreground")
	flag.Bool("s", true, "process requests one at a time")
	flag.Parse()
	if flag.NArg() == 0 {
		return errors.New("usage: sqlitefs [-db FILE] MOUNT [-f -s]")
	}
	for _, a := range flag.Args()[1:] {
		if a != "-f" && a != "-s" {
			return errors.New("supported mount flags: -f -s")
		}
	}
	mount, e := filepath.EvalSymlinks(flag.Arg(0))
	if e != nil {
		return e
	}
	mount, e = filepath.Abs(mount)
	if e != nil {
		return e
	}
	dbPath, e := filepath.Abs(*db)
	if e != nil {
		return e
	}
	if resolved, err := filepath.EvalSymlinks(dbPath); err == nil {
		dbPath = resolved
	} else {
		if !os.IsNotExist(err) {
			return err
		}
		if _, err = os.Lstat(dbPath); err == nil {
			return errors.New("database symlink has no target")
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(dbPath))
		if err != nil {
			return err
		}
		dbPath = filepath.Join(parent, filepath.Base(dbPath))
	}
	rel, e := filepath.Rel(mount, dbPath)
	if e != nil || (rel != ".." && !strings.HasPrefix(rel, "../")) {
		return errors.New("database must be outside mount")
	}
	st, e := store.Open(dbPath)
	if e != nil {
		return e
	}
	defer st.Close()
	zero := time.Duration(0)
	srv, e := fs.Mount(mount, &inode{db: st, name: "/"}, &fs.Options{
		MountOptions: fuse.MountOptions{FsName: "sqlitefs", Name: "sqlitefs", SingleThreaded: true, Options: []string{"default_permissions"}},
		EntryTimeout: &zero, AttrTimeout: &zero,
		RootStableAttr:  &fs.StableAttr{Ino: 1, Mode: syscall.S_IFDIR},
		NullPermissions: true,
	})
	if e != nil {
		return e
	}
	done := make(chan struct{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		select {
		case <-done:
		case <-ctx.Done():
			if e := srv.Unmount(); e != nil {
				log.Print(e)
			}
		}
	}()
	log.Printf("mounted %s, database %s", mount, dbPath)
	srv.Wait()
	close(done)
	return nil
}
func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
