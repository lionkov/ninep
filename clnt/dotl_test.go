// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package clnt

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/lionkov/ninep"
	"github.com/lionkov/ninep/srv/ufs"
)

// mountL mounts a ufs server exporting root, under its mapped model,
// speaking 9P2000.L.
func mountL(t *testing.T, root string) *Clnt {
	u := &ufs.Ufs{Root: root}
	u.Dotl = true
	c := mountVersion(t, u, "9P2000.L")
	if !c.Dotl {
		t.Fatal("did not negotiate 9P2000.L")
	}
	return c
}

// wantErrno reports whether err is a *ninep.Error with the errno e.
func wantErrno(t *testing.T, what string, err error, e uint32) {
	t.Helper()
	if nerr, ok := err.(*ninep.Error); !ok || nerr.Errornum != e {
		t.Errorf("%s: got %v, want errno %d", what, err, e)
	}
}

// The client speaks what it asks for if the server does, and a lesser
// dialect if the server speaks only that.
func TestConnectVersion(t *testing.T) {
	for _, tc := range []struct {
		dotl       bool // the server speaks 9P2000.L
		version    string
		dotu, wntl bool
	}{
		{true, "9P2000.L", false, true},
		{true, "9P2000.u", true, false},
		{true, "9P2000", false, false},
		{false, "9P2000.L", true, false},
	} {
		u := &ufs.Ufs{Root: t.TempDir()}
		u.Dotl = tc.dotl
		c := mountVersion(t, u, tc.version)
		if c.Dotu != tc.dotu || c.Dotl != tc.wntl {
			t.Errorf("asked for %s of a server with Dotl %v: Dotu %v, Dotl %v", tc.version, tc.dotl, c.Dotu, c.Dotl)
		}
	}

	_, cconn := net.Pipe()
	defer cconn.Close()
	if _, err := ConnectVersion(cconn, 8192, "9P2000.x"); err == nil {
		t.Errorf("connected asking for 9P2000.x")
	}
}

// FCreate, FOpen, FStat, FSync and Seek work on 9P2000.L, and its errors
// carry Linux's errno and the host's words for it.
func TestDotlFiles(t *testing.T) {
	c := mountL(t, t.TempDir())
	uid := uint32(c.Root.User.Id())

	f, err := c.FCreate("/f", 0640, ninep.ORDWR)
	if err != nil {
		t.Fatalf("FCreate: %v", err)
	}
	if _, err := f.Write([]byte("hello")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := c.FSync(f.Fid()); err != nil {
		t.Errorf("FSync: %v", err)
	}
	if off, err := f.Seek(0, 2); err != nil || off != 5 {
		t.Errorf("Seek to the end: %d, %v", off, err)
	}
	f.Close()

	if _, err := c.FCreate("/d", ninep.DMDIR|0750, ninep.OREAD); err != nil {
		t.Fatalf("FCreate of a directory: %v", err)
	}

	for _, tc := range []struct {
		path, name string
		mode       uint32
	}{
		{"/f", "f", 0640},
		{"d/", "d", ninep.DMDIR | 0750},
		{"/", "/", ninep.DMDIR | 0700},
	} {
		d, err := c.FStat(tc.path)
		if err != nil {
			t.Errorf("FStat %s: %v", tc.path, err)
			continue
		}
		if d.Name != tc.name || d.Mode&^0777 != tc.mode&^0777 || tc.path != "/" && (d.Mode != tc.mode || d.Uidnum != uid) {
			t.Errorf("FStat %s: name %q, mode %#o, uid %d", tc.path, d.Name, d.Mode, d.Uidnum)
		}
	}

	g, err := c.FOpen("/f", ninep.OREAD)
	if err != nil {
		t.Fatalf("FOpen: %v", err)
	}
	b := make([]byte, 10)
	if n, err := g.Read(b); err != nil || string(b[:n]) != "hello" {
		t.Errorf("read back %q, %v", b[:n], err)
	}
	g.Close()

	_, err = c.FOpen("/nonexistent", ninep.OREAD)
	wantErrno(t, "FOpen of a file not there", err, ninep.ENOENT)
	if err != nil && !strings.Contains(err.Error(), "no such file") {
		t.Errorf("FOpen of a file not there: %q, want the host's words for ENOENT", err)
	}
	_, err = c.FOpen("/f", ninep.OREAD|ninep.ORCLOSE)
	wantErrno(t, "FOpen with ORCLOSE", err, ninep.EINVAL)
	_, err = c.FCreate("/l", ninep.DMSYMLINK|0777, ninep.OREAD)
	wantErrno(t, "FCreate of a symlink", err, ninep.EINVAL)
}

// Readdir on 9P2000.L returns the directory's files with their stats, n
// at a time, and Dirents its entries without them.
func TestDotlReaddir(t *testing.T) {
	root := t.TempDir()
	const files = 30
	want := []string{"link"}
	for i := 0; i < files; i++ {
		name := fmt.Sprint(i)
		want = append(want, name)
		if err := os.WriteFile(filepath.Join(root, name), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	c := mountL(t, root)
	if _, err := c.Symlink(c.Root, "link", "0", 0); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	dir, err := c.FOpen("/", ninep.OREAD)
	if err != nil {
		t.Fatalf("FOpen: %v", err)
	}
	defer dir.Close()

	read := func() []string {
		t.Helper()
		var names []string
		for {
			d, err := dir.Readdir(7)
			if err != nil && err != io.EOF {
				t.Fatalf("Readdir: %v", err)
			}
			if len(d) > 7 {
				t.Fatalf("Readdir(7) returned %d entries", len(d))
			}
			for _, e := range d {
				names = append(names, e.Name)
				if e.Name == "link" && (e.Mode&ninep.DMSYMLINK == 0 || e.Ext != "0") {
					t.Errorf("the symlink: mode %#o, ext %q", e.Mode, e.Ext)
				}
			}
			if err == io.EOF {
				sort.Strings(names)
				return names
			}
		}
	}
	sort.Strings(want)
	if names := read(); strings.Join(names, " ") != strings.Join(want, " ") {
		t.Errorf("Readdir: %q, want %q", names, want)
	}

	if _, err := dir.Seek(0, 0); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	ents, err := dir.Dirents(0)
	if err != io.EOF || len(ents) != files+3 || ents[0].Name != "." || ents[1].Name != ".." {
		t.Errorf("Dirents: %d entries, %v; want %d with . and ..", len(ents), err, files+3)
	}

	if _, err := NewFile(dir.Fid(), 0).Readdir(0); err != errNoDirfid {
		t.Errorf("Readdir of a File without a walking fid: %v", err)
	}
}

// walk returns a new fid of name, walked from the root.
func walk(t *testing.T, c *Clnt, names ...string) *Fid {
	t.Helper()
	fid := c.FidAlloc()
	if _, err := c.Walk(c.Root, fid, names); err != nil {
		t.Fatalf("Walk %q: %v", names, err)
	}
	fid.User = c.Root.User
	return fid
}

// The low-level methods carry each 9P2000.L message.
func TestDotlMessages(t *testing.T) {
	root := t.TempDir()
	c := mountL(t, root)

	if st, err := c.Statfs(c.Root); err != nil || st.Bsize == 0 {
		t.Errorf("Statfs: %+v, %v", st, err)
	}
	if _, err := c.Mkdir(c.Root, "d", 0755, 0); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if _, err := c.Mknod(c.Root, "p", ninep.SIFIFO|0600, 0, 0, 0); err != nil {
		t.Errorf("Mknod: %v", err)
	}

	f := walk(t, c)
	if err := c.Lcreate(f, "f", ninep.LORDWR, 0644, 0); err != nil {
		t.Fatalf("Lcreate: %v", err)
	}
	if _, err := c.Write(f, []byte("data"), 0); err != nil {
		t.Errorf("Write: %v", err)
	}

	if _, err := c.Symlink(c.Root, "l", "f", 0); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	if target, err := c.Readlink(walk(t, c, "l")); err != nil || target != "f" {
		t.Errorf("Readlink: %q, %v", target, err)
	}

	g := walk(t, c, "f")
	if err := c.Setattr(g, &ninep.SetAttr{Valid: ninep.SAMODE | ninep.SAUID, Mode: 0600, Uid: 4321}); err != nil {
		t.Errorf("Setattr: %v", err)
	}
	if a, err := c.Getattr(g, ninep.GABASIC); err != nil || a.Mode != ninep.SIFREG|0600 || a.Uid != 4321 || a.Size != 4 {
		t.Errorf("Getattr: %+v, %v", a, err)
	}

	d := walk(t, c, "d")
	if err := c.Lrename(g, d, "moved"); err != nil {
		t.Errorf("Lrename: %v", err)
	}
	if err := c.Renameat(d, "moved", c.Root, "back"); err != nil {
		t.Errorf("Renameat: %v", err)
	}
	if err := c.Link(d, g, "hard"); err != nil {
		t.Errorf("Link: %v", err)
	}
	if a, err := c.Getattr(g, ninep.GABASIC); err != nil || a.Nlink != 2 {
		t.Errorf("Getattr after Link: %+v, %v", a, err)
	}
	wantErrno(t, "Unlinkat of a full directory", c.Unlinkat(c.Root, "d", ninep.ATREMOVEDIR), ninep.ENOTEMPTY)
	if err := c.Unlinkat(d, "hard", 0); err != nil {
		t.Errorf("Unlinkat: %v", err)
	}
	if err := c.Unlinkat(c.Root, "d", ninep.ATREMOVEDIR); err != nil {
		t.Errorf("Unlinkat of a directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "back")); err != nil {
		t.Errorf("after the renames: %v", err)
	}

	h := walk(t, c, "back")
	if err := c.Lopen(h, ninep.LORDWR); err != nil {
		t.Fatalf("Lopen: %v", err)
	}
	if s, err := c.Llock(f, &ninep.Lock{Type: ninep.LTWRLCK, ProcID: 1, ClientID: "test"}); err != nil || s != ninep.LSSUCCESS {
		t.Errorf("Llock: %d, %v", s, err)
	}
	if s, err := c.Llock(h, &ninep.Lock{Type: ninep.LTWRLCK, ProcID: 2, ClientID: "test"}); err != nil || s != ninep.LSBLOCKED {
		t.Errorf("Llock of a file another process has locked: %d, %v", s, err)
	}
	if l, err := c.Getlock(h, &ninep.Lock{Type: ninep.LTRDLCK, ProcID: 2, ClientID: "test"}); err != nil || l.Type != ninep.LTWRLCK {
		t.Errorf("Getlock: %+v, %v", l, err)
	}
	ents, err := c.Readdir(h, 0, 4096)
	wantErrno(t, "Readdir of a file", err, ninep.EINVAL)
	if len(ents) != 0 {
		t.Errorf("Readdir of a file: %v", ents)
	}
}

// The extended attribute helpers set, read, list and remove attributes;
// a refused set, which the clunk reports, is an error.
func TestDotlXattrs(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	c := mountL(t, root)
	f := walk(t, c, "f")

	if err := c.Setxattr(f, "user.test", []byte("value"), 0); err != nil {
		t.Fatalf("Setxattr: %v", err)
	}
	if v, err := c.Getxattr(f, "user.test"); err != nil || string(v) != "value" {
		t.Errorf("Getxattr: %q, %v", v, err)
	}
	if names, err := c.Listxattr(f); err != nil || strings.Join(names, " ") != "user.test" {
		t.Errorf("Listxattr: %q, %v", names, err)
	}
	wantErrno(t, "Setxattr with XATTRCREATE of an attribute there",
		c.Setxattr(f, "user.test", []byte("again"), ninep.XATTRCREATE), ninep.EEXIST)
	if err := c.Removexattr(f, "user.test"); err != nil {
		t.Errorf("Removexattr: %v", err)
	}
	_, err := c.Getxattr(f, "user.test")
	wantErrno(t, "Getxattr of a removed attribute", err, 61) // ENODATA
}
