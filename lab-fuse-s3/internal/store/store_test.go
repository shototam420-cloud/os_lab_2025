package store

import (
	"bytes"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
)

func TestOperations(t *testing.T) {
	file := filepath.Join(t.TempDir(), "test.db")
	s, e := Open(file)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { s.Close() }()
	want := func(t *testing.T, got, expected error) {
		t.Helper()
		if !errors.Is(got, expected) {
			t.Fatalf("got %v, want %v", got, expected)
		}
	}
	create := func(t *testing.T, p string) { t.Helper(); want(t, s.Create(p, "file", 0644), nil) }
	cases := []struct {
		name string
		f    func(*testing.T)
	}{
		{"root", func(t *testing.T) {
			n, e := s.Stat("/")
			want(t, e, nil)
			if n.ID != 1 || n.Kind != "dir" {
				t.Fatal(n)
			}
		}},
		{"nested mkdir", func(t *testing.T) {
			want(t, s.Create("/a", "dir", 0750), nil)
			want(t, s.Create("/a/b", "dir", 0700), nil)
		}},
		{"duplicate", func(t *testing.T) { want(t, s.Create("/a/b", "file", 0600), syscall.EEXIST) }},
		{"missing parent", func(t *testing.T) { want(t, s.Create("/missing/f", "file", 0600), syscall.ENOENT) }},
		{"create and mode", func(t *testing.T) {
			create(t, "/a/b/f")
			n, e := s.Stat("/a/b/f")
			want(t, e, nil)
			if n.Mode != 0644 || n.Size != 0 {
				t.Fatal(n)
			}
		}},
		{"list", func(t *testing.T) {
			got, e := s.List("/a/b")
			want(t, e, nil)
			if !reflect.DeepEqual(got, []string{".", "..", "f"}) {
				t.Fatal(got)
			}
		}},
		{"sparse write", func(t *testing.T) {
			n, e := s.Write("/a/b/f", 4, []byte("ab"))
			want(t, e, nil)
			if n != 2 {
				t.Fatal(n)
			}
		}},
		{"offset read", func(t *testing.T) {
			b := make([]byte, 8)
			n, e := s.Read("/a/b/f", 2, b)
			want(t, e, nil)
			if !bytes.Equal(b[:n], []byte{0, 0, 'a', 'b'}) {
				t.Fatalf("%x", b[:n])
			}
		}},
		{"read eof", func(t *testing.T) {
			n, e := s.Read("/a/b/f", 6, make([]byte, 2))
			want(t, e, nil)
			if n != 0 {
				t.Fatal(n)
			}
		}},
		{"negative offset", func(t *testing.T) {
			_, e := s.Write("/a/b/f", -1, []byte("x"))
			want(t, e, syscall.EINVAL)
			_, e = s.Read("/a/b/f", -1, nil)
			want(t, e, syscall.EINVAL)
		}},
		{"limit and overflow", func(t *testing.T) {
			_, e := s.Write("/a/b/f", math.MaxInt64, []byte("x"))
			want(t, e, syscall.EFBIG)
			want(t, s.Truncate("/a/b/f", MaxSize+1), syscall.EFBIG)
		}},
		{"directory errors", func(t *testing.T) {
			_, e := s.Read("/a", 0, make([]byte, 1))
			want(t, e, syscall.EISDIR)
			want(t, s.Remove("/a", true), syscall.ENOTEMPTY)
			want(t, s.Remove("/a", false), syscall.EISDIR)
		}},
		{"truncate to zero", func(t *testing.T) {
			want(t, s.Truncate("/a/b/f", 0), nil)
			n, e := s.Stat("/a/b/f")
			want(t, e, nil)
			if n.Size != 0 {
				t.Fatal(n)
			}
		}},
		{"truncate grows with zeroes", func(t *testing.T) {
			want(t, s.Truncate("/a/b/f", 4), nil)
			b := make([]byte, 4)
			n, e := s.Read("/a/b/f", 0, b)
			want(t, e, nil)
			if n != 4 || !bytes.Equal(b, make([]byte, 4)) {
				t.Fatal(b)
			}
		}},
		{"unlink then rmdir", func(t *testing.T) {
			want(t, s.Remove("/a/b/f", false), nil)
			want(t, s.Remove("/a/b", true), nil)
			_, e := s.Stat("/a/b")
			want(t, e, syscall.ENOENT)
		}},
		{"restart persistence", func(t *testing.T) {
			create(t, "/a/kept")
			_, e := s.Write("/a/kept", 0, []byte("persist"))
			want(t, e, nil)
			want(t, s.Close(), nil)
			s, e = Open(file)
			if e != nil {
				t.Fatal(e)
			}
			b := make([]byte, 8)
			n, e := s.Read("/a/kept", 0, b)
			want(t, e, nil)
			if string(b[:n]) != "persist" {
				t.Fatal(b)
			}
		}},
	}
	for _, c := range cases {
		if !t.Run(c.name, c.f) {
			break
		}
	}
}
