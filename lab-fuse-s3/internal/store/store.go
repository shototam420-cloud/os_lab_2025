package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	_ "modernc.org/sqlite"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed schema.sql
var schema string

const MaxSize = 8 << 20

type Store struct{ db *sql.DB }
type Node struct {
	ID                      int64
	Kind                    string
	Mode                    uint32
	Size, Created, Modified int64
}
type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func Open(filename string) (*Store, error) {
	abs, e := filepath.Abs(filename)
	if e != nil {
		return nil, e
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	q := u.Query()
	for _, p := range []string{"busy_timeout(5000)", "foreign_keys(ON)", "journal_mode(WAL)", "synchronous(FULL)"} {
		q.Add("_pragma", p)
	}
	u.RawQuery = q.Encode()
	db, e := sql.Open("sqlite", u.String())
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if _, e = db.Exec(schema); e != nil {
		db.Close()
		return nil, e
	}
	return &Store{db}, nil
}
func (s *Store) Close() error { return s.db.Close() }
func node(ctx context.Context, q queryer, where string, args ...any) (Node, error) {
	var n Node
	e := q.QueryRowContext(ctx, "SELECT id,kind,mode,size,ctime,mtime FROM nodes WHERE "+where, args...).Scan(&n.ID, &n.Kind, &n.Mode, &n.Size, &n.Created, &n.Modified)
	if errors.Is(e, sql.ErrNoRows) {
		e = syscall.ENOENT
	}
	return n, e
}
func lookup(ctx context.Context, q queryer, p string) (Node, error) {
	if !strings.HasPrefix(p, "/") {
		return Node{}, syscall.EINVAL
	}
	n, e := node(ctx, q, "id=1")
	for _, part := range strings.Split(strings.Trim(path.Clean(p), "/"), "/") {
		if e != nil || part == "" {
			break
		}
		if n.Kind != "dir" {
			return Node{}, syscall.ENOTDIR
		}
		n, e = node(ctx, q, "parent_id=? AND name=?", n.ID, part)
	}
	return n, e
}
func (s *Store) Stat(p string) (Node, error) { return lookup(context.Background(), s.db, p) }
func (s *Store) List(p string) ([]string, error) {
	n, e := s.Stat(p)
	if e != nil {
		return nil, e
	}
	if n.Kind != "dir" {
		return nil, syscall.ENOTDIR
	}
	rows, e := s.db.Query("SELECT name FROM nodes WHERE parent_id=? ORDER BY name", n.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	names := []string{".", ".."}
	for rows.Next() {
		var name string
		if e = rows.Scan(&name); e != nil {
			return nil, e
		}
		names = append(names, name)
	}
	return names, rows.Err()
}
func (s *Store) mutate(f func(context.Context, *sql.Conn) error) error {
	ctx := context.Background()
	c, e := s.db.Conn(ctx)
	if e != nil {
		return e
	}
	defer c.Close()
	// Получаем право записи до чтения BLOB, затем фиксируем данные и размер вместе.
	if _, e = c.ExecContext(ctx, "BEGIN IMMEDIATE"); e != nil {
		return e
	}
	defer c.ExecContext(ctx, "ROLLBACK")
	if e = f(ctx, c); e != nil {
		return e
	}
	_, e = c.ExecContext(ctx, "COMMIT")
	return e
}
func (s *Store) Create(p, kind string, mode uint32) error {
	if !strings.HasPrefix(p, "/") {
		return syscall.EINVAL
	}
	p = path.Clean(p)
	if p == "/" {
		return syscall.EEXIST
	}
	parent, name := path.Split(p)
	if len(name) > 255 {
		return syscall.ENAMETOOLONG
	}
	return s.mutate(func(ctx context.Context, c *sql.Conn) error {
		n, e := lookup(ctx, c, parent)
		if e != nil {
			return e
		}
		if n.Kind != "dir" {
			return syscall.ENOTDIR
		}
		if _, e = node(ctx, c, "parent_id=? AND name=?", n.ID, name); e == nil {
			return syscall.EEXIST
		}
		if !errors.Is(e, syscall.ENOENT) {
			return e
		}
		now := time.Now().Unix()
		_, e = c.ExecContext(ctx, "INSERT INTO nodes(parent_id,name,kind,mode,size,data,ctime,mtime) VALUES(?,?,?,?,0,X'',?,?)", n.ID, name, kind, mode&0777, now, now)
		if e != nil {
			return e
		}
		_, e = c.ExecContext(ctx, "UPDATE nodes SET mtime=? WHERE id=?", now, n.ID)
		return e
	})
}
func (s *Store) Remove(p string, dir bool) error {
	if path.Clean(p) == "/" {
		return syscall.EBUSY
	}
	return s.mutate(func(ctx context.Context, c *sql.Conn) error {
		n, e := lookup(ctx, c, p)
		if e != nil {
			return e
		}
		if dir && n.Kind != "dir" {
			return syscall.ENOTDIR
		}
		if !dir && n.Kind == "dir" {
			return syscall.EISDIR
		}
		var children int
		if e = c.QueryRowContext(ctx, "SELECT count(*) FROM nodes WHERE parent_id=?", n.ID).Scan(&children); e != nil {
			return e
		}
		if children > 0 {
			return syscall.ENOTEMPTY
		}
		if _, e = c.ExecContext(ctx, "UPDATE nodes SET mtime=? WHERE id=(SELECT parent_id FROM nodes WHERE id=?)", time.Now().Unix(), n.ID); e != nil {
			return e
		}
		_, e = c.ExecContext(ctx, "DELETE FROM nodes WHERE id=?", n.ID)
		return e
	})
}
func file(ctx context.Context, q queryer, p string) (Node, error) {
	n, e := lookup(ctx, q, p)
	if e == nil && n.Kind != "file" {
		e = syscall.EISDIR
	}
	return n, e
}
func (s *Store) CheckFile(p string) error { _, e := file(context.Background(), s.db, p); return e }
func (s *Store) Read(p string, offset int64, dst []byte) (int, error) {
	if offset < 0 {
		return 0, syscall.EINVAL
	}
	ctx := context.Background()
	n, e := file(ctx, s.db, p)
	if e != nil || offset >= n.Size || len(dst) == 0 {
		return 0, e
	}
	var data []byte
	e = s.db.QueryRow("SELECT substr(data,?,?) FROM nodes WHERE id=?", offset+1, len(dst), n.ID).Scan(&data)
	return copy(dst, data), e
}
func (s *Store) change(p string, f func([]byte) []byte) error {
	return s.mutate(func(ctx context.Context, c *sql.Conn) error {
		n, e := file(ctx, c, p)
		if e != nil {
			return e
		}
		var data []byte
		if e = c.QueryRowContext(ctx, "SELECT data FROM nodes WHERE id=?", n.ID).Scan(&data); e != nil {
			return e
		}
		data = f(data)
		_, e = c.ExecContext(ctx, "UPDATE nodes SET data=?,size=?,mtime=? WHERE id=?", data, len(data), time.Now().Unix(), n.ID)
		return e
	})
}
func (s *Store) Write(p string, offset int64, data []byte) (int, error) {
	if offset < 0 {
		return 0, syscall.EINVAL
	}
	if offset > MaxSize || int64(len(data)) > MaxSize-offset {
		return 0, syscall.EFBIG
	}
	if len(data) == 0 {
		return 0, s.CheckFile(p)
	}
	e := s.change(p, func(old []byte) []byte {
		end := int(offset) + len(data)
		if end > len(old) {
			old = append(old, make([]byte, end-len(old))...)
		}
		copy(old[int(offset):], data)
		return old
	})
	if e != nil {
		return 0, e
	}
	return len(data), nil
}
func (s *Store) Truncate(p string, size int64) error {
	if size < 0 {
		return syscall.EINVAL
	}
	if size > MaxSize {
		return syscall.EFBIG
	}
	return s.change(p, func(old []byte) []byte {
		data := make([]byte, int(size))
		copy(data, old)
		return data
	})
}
func (s *Store) SetMtime(p string, mtime int64) error {
	return s.mutate(func(ctx context.Context, c *sql.Conn) error {
		n, e := lookup(ctx, c, p)
		if e != nil {
			return e
		}
		_, e = c.ExecContext(ctx, "UPDATE nodes SET mtime=? WHERE id=?", mtime, n.ID)
		return e
	})
}
