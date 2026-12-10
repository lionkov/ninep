// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"syscall"
	"testing"
	"time"

	"github.com/lionkov/ninep"
	"golang.org/x/sys/unix"
)

// lclient speaks raw 9P2000.L to a ufs server over a pipe; clnt does not
// speak it.
type lclient struct {
	t    *testing.T
	conn net.Conn
	user ninep.User
	next uint32 // the next fid to hand out
}

const rootFid = 1

// startL starts a 9P2000.L server exporting root, under the mapped model
// or with passthrough, and attaches rootFid to the tree.
func startL(t *testing.T, root string, passthrough bool) *lclient {
	return connectL(t, newL(t, root, passthrough))
}

// newL starts a 9P2000.L server exporting root, under the mapped model or
// with passthrough.
func newL(t *testing.T, root string, passthrough bool) *Ufs {
	u := new(Ufs)
	u.Id = "ufs"
	u.Root = root
	u.Dotl = true
	u.Passthrough = passthrough
	if !u.Start(u) {
		t.Fatal("Start failed")
	}
	return u
}

// connectL connects a client to u and attaches rootFid to the tree.
func connectL(t *testing.T, u *Ufs) *lclient {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	sconn, cconn := net.Pipe()
	t.Cleanup(func() { cconn.Close() })
	cconn.SetDeadline(time.Now().Add(20 * time.Second))
	u.NewConn(sconn)

	c := &lclient{t: t, conn: cconn, user: user, next: rootFid + 1}
	c.send(ninep.NOTAG, func(fc *ninep.Fcall) error {
		return ninep.PackTversion(fc, 8192+ninep.IOHDRSZ, "9P2000.L")
	})
	if rc := c.recv(); rc.Type != ninep.Rversion || rc.Version != "9P2000.L" {
		t.Fatalf("Tversion: got %v", rc)
	}
	c.ok("attach", ninep.Rattach, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, rootFid, ninep.NOFID, user.Name(), "", uint32(user.Id()), true)
	})
	return c
}

func (c *lclient) send(tag uint16, pack func(*ninep.Fcall) error) {
	fc := ninep.NewFcall(8192 + ninep.IOHDRSZ)
	if err := pack(fc); err != nil {
		c.t.Fatalf("pack: %v", err)
	}
	ninep.SetTag(fc, tag)
	if _, err := c.conn.Write(fc.Pkt); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

func (c *lclient) recv() *ninep.Fcall {
	buf := make([]byte, 8192+ninep.IOHDRSZ)
	if _, err := io.ReadFull(c.conn, buf[:4]); err != nil {
		c.t.Fatalf("read size: %v", err)
	}
	sz, _ := ninep.Gint32(buf)
	if _, err := io.ReadFull(c.conn, buf[4:sz]); err != nil {
		c.t.Fatalf("read message: %v", err)
	}
	fc, err, _ := ninep.Unpack(buf[:sz], true)
	if err != nil {
		c.t.Fatalf("unpack: %v", err)
	}
	return fc
}

func (c *lclient) rpc(pack func(*ninep.Fcall) error) *ninep.Fcall {
	c.send(1, pack)
	return c.recv()
}

// ok sends a request that must be answered with an rtype, and returns
// the reply.
func (c *lclient) ok(what string, rtype uint8, pack func(*ninep.Fcall) error) *ninep.Fcall {
	c.t.Helper()
	rc := c.rpc(pack)
	if rc.Type != rtype {
		c.t.Fatalf("%s: got %v", what, rc)
	}
	return rc
}

// fails sends a request that must fail with the host's errno e.
func (c *lclient) fails(what string, e syscall.Errno, pack func(*ninep.Fcall) error) {
	c.t.Helper()
	rc := c.rpc(pack)
	if want := ninep.LinuxErrno(e); rc.Type != ninep.Rlerror || rc.Errornum != want {
		c.t.Errorf("%s: got %v, want Rlerror %d (%v)", what, rc, want, e)
	}
}

func (c *lclient) fid() uint32 {
	c.next++
	return c.next - 1
}

// walk returns a new fid walked from fid through names.
func (c *lclient) walk(fid uint32, names ...string) uint32 {
	c.t.Helper()
	nfid := c.fid()
	if rc := c.ok("walk", ninep.Rwalk, func(fc *ninep.Fcall) error {
		return ninep.PackTwalk(fc, fid, nfid, names)
	}); len(rc.Wqid) != len(names) {
		c.t.Fatalf("walk %q stopped after %d names", names, len(rc.Wqid))
	}
	return nfid
}

func (c *lclient) lopen(fid, flags uint32) {
	c.t.Helper()
	c.ok("lopen", ninep.Rlopen, func(fc *ninep.Fcall) error { return ninep.PackTlopen(fc, fid, flags) })
}

// lcreate creates name in the directory rootFid, and returns the fid of
// the new file, open with flags.
func (c *lclient) lcreate(name string, flags, mode, gid uint32) uint32 {
	c.t.Helper()
	fid := c.walk(rootFid)
	c.ok("lcreate "+name, ninep.Rlcreate, func(fc *ninep.Fcall) error {
		return ninep.PackTlcreate(fc, fid, name, flags, mode, gid)
	})
	return fid
}

func (c *lclient) getattr(fid uint32) *ninep.Attr {
	c.t.Helper()
	rc := c.ok("getattr", ninep.Rgetattr, func(fc *ninep.Fcall) error {
		return ninep.PackTgetattr(fc, fid, ninep.GAALL)
	})
	return &rc.Attr
}

func (c *lclient) setattr(fid uint32, sa *ninep.SetAttr) {
	c.t.Helper()
	c.ok("setattr", ninep.Rsetattr, func(fc *ninep.Fcall) error { return ninep.PackTsetattr(fc, fid, sa) })
}

func (c *lclient) write(fid uint32, off uint64, data string) {
	c.t.Helper()
	c.ok("write", ninep.Rwrite, func(fc *ninep.Fcall) error {
		return ninep.PackTwrite(fc, fid, off, uint32(len(data)), []byte(data))
	})
}

func (c *lclient) read(fid uint32, off uint64, count uint32) string {
	c.t.Helper()
	rc := c.ok("read", ninep.Rread, func(fc *ninep.Fcall) error { return ninep.PackTread(fc, fid, off, count) })
	return string(rc.Data)
}

func (c *lclient) clunk(fid uint32) *ninep.Fcall {
	return c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, fid) })
}

func (c *lclient) readdir(fid uint32, off uint64, count uint32) []ninep.Dirent {
	c.t.Helper()
	rc := c.ok("readdir", ninep.Rreaddir, func(fc *ninep.Fcall) error {
		return ninep.PackTreaddir(fc, fid, off, count)
	})
	var ents []ninep.Dirent
	for b := rc.Data; len(b) > 0; {
		d, rest, err := ninep.UnpackDirent(b)
		if err != nil {
			c.t.Fatalf("readdir: %v", err)
		}
		ents = append(ents, *d)
		b = rest
	}
	return ents
}

// getxattr returns the value of fid's attribute name, or of its list of
// attribute names if name is empty, or the reply that refused it.
func (c *lclient) getxattr(fid uint32, name string) ([]byte, *ninep.Fcall) {
	c.t.Helper()
	xfid := c.fid()
	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTxattrwalk(fc, fid, xfid, name) })
	if rc.Type != ninep.Rxattrwalk {
		return nil, rc
	}
	value := c.read(xfid, 0, uint32(rc.AttrSize))
	c.clunk(xfid)
	return []byte(value), nil
}

// setxattr sets the attribute name of fid, which is not open, removing it
// if value is empty, and returns the reply of the clunk that does it.
func (c *lclient) setxattr(fid uint32, name, value string, flags uint32) *ninep.Fcall {
	c.t.Helper()
	xfid := c.walk(fid)
	c.ok("xattrcreate "+name, ninep.Rxattrcreate, func(fc *ninep.Fcall) error {
		return ninep.PackTxattrcreate(fc, xfid, name, uint64(len(value)), flags)
	})
	if value != "" {
		c.write(xfid, 0, value)
	}
	return c.clunk(xfid)
}

// hostXattr returns the host's value of the attribute name of the file at
// p, as a number if it is a mapped model's attribute.
func hostXattr(t *testing.T, p, name string) uint64 {
	t.Helper()
	var buf [8]byte
	n, err := unix.Lgetxattr(p, name, buf[:])
	if err != nil {
		t.Fatalf("getxattr %s of %s: %v", name, p, err)
	}
	return binary.LittleEndian.Uint64(append(buf[:n], make([]byte, 8-n)...))
}

func hostMode(t *testing.T, p string) uint32 {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Lstat(p, &st); err != nil {
		t.Fatal(err)
	}
	return uint32(st.Mode)
}

// The files a client makes under the mapped model are regular files and
// directories of the server's, 0600 and 0700, whose attributes hold what
// the client asked for.
func TestDotlMappedCreate(t *testing.T) {
	_, root := testTree(t)
	c := startL(t, root, false)
	uid := uint32(c.user.Id())
	const gid = 4242

	f := c.lcreate("file2", ninep.LORDWR, 0640, gid)
	c.write(f, 0, "data")
	if got := c.read(f, 0, 100); got != "data" {
		t.Errorf("read back %q", got)
	}

	dir := c.walk(rootFid)
	c.ok("mkdir", ninep.Rmkdir, func(fc *ninep.Fcall) error { return ninep.PackTmkdir(fc, dir, "d", 0755, gid) })
	c.ok("symlink", ninep.Rsymlink, func(fc *ninep.Fcall) error {
		return ninep.PackTsymlink(fc, dir, "l", "some/target", gid)
	})
	c.ok("mknod", ninep.Rmknod, func(fc *ninep.Fcall) error {
		return ninep.PackTmknod(fc, dir, "c", unix.S_IFCHR|0620, 1, 3, gid)
	})
	c.ok("mknod", ninep.Rmknod, func(fc *ninep.Fcall) error {
		return ninep.PackTmknod(fc, dir, "p", unix.S_IFIFO|0644, 0, 0, gid)
	})

	for _, tc := range []struct {
		name     string
		mode     uint32 // the client's
		hostMode uint32
		rdev     uint64
	}{
		{"file2", unix.S_IFREG | 0640, unix.S_IFREG | 0600, 0},
		{"d", unix.S_IFDIR | 0755, unix.S_IFDIR | 0700, 0},
		{"l", unix.S_IFLNK | 0777, unix.S_IFREG | 0600, 0},
		{"c", unix.S_IFCHR | 0620, unix.S_IFREG | 0600, ninep.LinuxDev(1, 3)},
		{"p", unix.S_IFIFO | 0644, unix.S_IFREG | 0600, 0},
	} {
		a := c.getattr(c.walk(rootFid, tc.name))
		if a.Mode != tc.mode || a.Uid != uid || a.Gid != gid || a.Rdev != tc.rdev {
			t.Errorf("%s: mode %o, uid %d, gid %d, rdev %x; want %o, %d, %d, %x",
				tc.name, a.Mode, a.Uid, a.Gid, a.Rdev, tc.mode, uid, gid, tc.rdev)
		}

		p := filepath.Join(root, tc.name)
		if m := hostMode(t, p); m != tc.hostMode {
			t.Errorf("%s: host mode %o, want %o", tc.name, m, tc.hostMode)
		}
		if v := hostXattr(t, p, mappedMode); v != uint64(tc.mode) {
			t.Errorf("%s: %s is %o, want %o", tc.name, mappedMode, v, tc.mode)
		}
	}

	l := c.walk(rootFid, "l")
	rc := c.ok("readlink", ninep.Rreadlink, func(fc *ninep.Fcall) error { return ninep.PackTreadlink(fc, l) })
	if rc.Target != "some/target" {
		t.Errorf("readlink: %q", rc.Target)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "l")); string(b) != "some/target" {
		t.Errorf("the symlink's file holds %q", b)
	}
}

// A file in the tree that has no attributes is root's, with its own mode.
// Tsetattr's mode, owner and group are the attributes', while its size and
// times are the host file's.
func TestDotlMappedSetattr(t *testing.T) {
	_, root := testTree(t)
	c := startL(t, root, false)
	p := filepath.Join(root, "file")
	f := c.walk(rootFid, "file")

	if a := c.getattr(f); a.Mode != unix.S_IFREG|0644 || a.Uid != 0 || a.Gid != 0 {
		t.Errorf("a file without attributes: mode %o, uid %d, gid %d; want %o, 0, 0",
			a.Mode, a.Uid, a.Gid, unix.S_IFREG|0644)
	}

	mtime := ninep.Timespec{Sec: 1000000000, Nsec: 5}
	c.setattr(f, &ninep.SetAttr{
		Valid: ninep.SAMODE | ninep.SAUID | ninep.SAGID | ninep.SASIZE | ninep.SAMTIME | ninep.SAMTIMESET,
		Mode:  04751, Uid: 1234, Gid: 5678, Size: 10, Mtime: mtime,
	})

	a := c.getattr(f)
	if a.Mode != unix.S_IFREG|04751 || a.Uid != 1234 || a.Gid != 5678 || a.Size != 10 || a.Mtime != mtime {
		t.Errorf("after setattr: mode %o, uid %d, gid %d, size %d, mtime %v",
			a.Mode, a.Uid, a.Gid, a.Size, a.Mtime)
	}

	var st unix.Stat_t
	if err := unix.Lstat(p, &st); err != nil {
		t.Fatal(err)
	}
	if st.Mode != unix.S_IFREG|0644 || st.Uid != uint32(os.Geteuid()) || st.Size != 10 {
		t.Errorf("the host file: mode %o, uid %d, size %d; want %o, %d, 10",
			st.Mode, st.Uid, st.Size, unix.S_IFREG|0644, os.Geteuid())
	}
}

// Under passthrough a file's mode is the one asked for, whatever the
// server's umask, and its symlinks and special files are the host's.
func TestDotlPassthrough(t *testing.T) {
	old := syscall.Umask(077)
	defer syscall.Umask(old)

	_, root := testTree(t)
	c := startL(t, root, true)
	gid := uint32(os.Getegid())

	c.lcreate("file2", ninep.LORDWR, 0666, gid)
	dir := c.walk(rootFid)
	c.ok("mkdir", ninep.Rmkdir, func(fc *ninep.Fcall) error { return ninep.PackTmkdir(fc, dir, "d", 01777, gid) })
	c.ok("symlink", ninep.Rsymlink, func(fc *ninep.Fcall) error {
		return ninep.PackTsymlink(fc, dir, "l", "file2", gid)
	})
	c.ok("mknod", ninep.Rmknod, func(fc *ninep.Fcall) error {
		return ninep.PackTmknod(fc, dir, "p", unix.S_IFIFO|0644, 0, 0, gid)
	})

	for name, want := range map[string]uint32{
		"file2": unix.S_IFREG | 0666,
		"d":     unix.S_IFDIR | 01777,
		"p":     unix.S_IFIFO | 0644,
	} {
		if m := hostMode(t, filepath.Join(root, name)); m != want {
			t.Errorf("%s: host mode %o, want %o", name, m, want)
		}
		if a := c.getattr(c.walk(rootFid, name)); a.Mode != want || a.Uid != uint32(os.Geteuid()) {
			t.Errorf("%s: mode %o, uid %d; want %o, %d", name, a.Mode, a.Uid, want, os.Geteuid())
		}
	}
	if target, err := os.Readlink(filepath.Join(root, "l")); err != nil || target != "file2" {
		t.Errorf("host symlink: %q, %v", target, err)
	}

	f := c.walk(rootFid, "file")
	c.setattr(f, &ninep.SetAttr{Valid: ninep.SAMODE, Mode: 0604})
	if m := hostMode(t, filepath.Join(root, "file")); m != unix.S_IFREG|0604 {
		t.Errorf("after setattr: host mode %o", m)
	}
	l := c.walk(rootFid, "l")
	c.fails("chmod of a symlink", unix.EOPNOTSUPP, func(fc *ninep.Fcall) error {
		return ninep.PackTsetattr(fc, l, &ninep.SetAttr{Valid: ninep.SAMODE, Mode: 0600})
	})
}

// Treaddir lists ".", ".." and the directory's files, each with the offset
// that resumes the listing after it.
func TestDotlReaddir(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		_, root := testTree(t)
		c := startL(t, root, passthrough)
		d := c.walk(rootFid)
		c.lopen(d, ninep.LORDONLY)

		ents := c.readdir(d, 0, 8192)
		var names []string
		types := map[string]uint8{}
		for i, e := range ents {
			names = append(names, e.Name)
			types[e.Name] = e.Type
			if e.Offset != uint64(i+1) {
				t.Errorf("entry %d %q: offset %d, want %d", i, e.Name, e.Offset, i+1)
			}
		}
		sort.Strings(names)
		if want := []string{".", "..", "file", "sub"}; !equal(names, want) {
			t.Fatalf("names %q, want %q", names, want)
		}

		fileType := uint8(ninep.DTREG)
		if !passthrough {
			fileType = ninep.DTUNKNOWN // it may be one of the client's symlinks
		}
		if types["."] != ninep.DTDIR || types["sub"] != ninep.DTDIR || types["file"] != fileType {
			t.Errorf("passthrough %v: types %v", passthrough, types)
		}
		if ents[0].Qid != ents[1].Qid {
			t.Errorf(`".." at the root is %v, not the root's %v`, ents[1].Qid, ents[0].Qid)
		}

		// Resume after the second entry, then read one entry at a time.
		if rest := c.readdir(d, ents[1].Offset, 8192); len(rest) != 2 || rest[0] != ents[2] {
			t.Errorf("resumed at %d: %v", ents[1].Offset, rest)
		}
		one, _ := ninep.PackDirent(make([]byte, 100), &ents[2])
		if got := c.readdir(d, ents[1].Offset, uint32(one)); len(got) != 1 || got[0] != ents[2] {
			t.Errorf("one entry: %v", got)
		}
		c.fails("readdir with no room for an entry", unix.EINVAL, func(fc *ninep.Fcall) error {
			return ninep.PackTreaddir(fc, d, 0, 10)
		})
		if got := c.readdir(d, 100, 8192); len(got) != 0 {
			t.Errorf("past the end: %v", got)
		}

		sub := c.walk(rootFid, "sub")
		c.lopen(sub, ninep.LORDONLY)
		if got := c.readdir(sub, 0, 8192); len(got) != 2 || got[1].Name != ".." || got[1].Qid != ents[0].Qid {
			t.Errorf(`sub: %v, want "." and ".." the root`, got)
		}
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A client neither reads, writes nor lists the mapped model's attributes;
// its own attributes reach the file.
func TestDotlXattrs(t *testing.T) {
	_, root := testTree(t)
	c := startL(t, root, false)
	c.lcreate("file2", ninep.LORDWR, 0644, 0)
	f := c.walk(rootFid, "file2")

	if rc := c.setxattr(f, "user.test", "hello", 0); rc.Type != ninep.Rclunk {
		t.Fatalf("setxattr: %v", rc)
	}
	if v, rc := c.getxattr(f, "user.test"); rc != nil || string(v) != "hello" {
		t.Errorf("getxattr: %q, %v", v, rc)
	}
	list, rc := c.getxattr(f, "")
	if rc != nil || string(list) != "user.test\x00" {
		t.Errorf("listxattr: %q, %v; want only user.test", list, rc)
	}

	if _, rc := c.getxattr(f, mappedUid); rc == nil || rc.Errornum != ninep.LinuxErrno(errNoAttr) {
		t.Errorf("getxattr %s: %v, want Rlerror %d", mappedUid, rc, ninep.LinuxErrno(errNoAttr))
	}
	x := c.walk(f)
	c.fails("xattrcreate "+mappedUid, unix.EACCES, func(fc *ninep.Fcall) error {
		return ninep.PackTxattrcreate(fc, x, mappedUid, 4, 0)
	})

	if rc := c.setxattr(f, "user.test", "again", ninep.XATTRCREATE); rc.Type != ninep.Rlerror ||
		rc.Errornum != ninep.LinuxErrno(unix.EEXIST) {
		t.Errorf("XATTRCREATE of an attribute there: %v", rc)
	}
	if rc := c.setxattr(f, "user.test", "", 0); rc.Type != ninep.Rclunk {
		t.Errorf("removexattr: %v", rc)
	}
	if _, rc := c.getxattr(f, "user.test"); rc == nil {
		t.Errorf("the attribute is still there")
	}
	if v := hostXattr(t, filepath.Join(root, "file2"), mappedUid); v != uint64(c.user.Id()) {
		t.Errorf("%s is %d after the client's changes", mappedUid, v)
	}
}

// Under passthrough a client sees every attribute.
func TestDotlPassthroughXattrs(t *testing.T) {
	_, root := testTree(t)
	if err := unix.Lsetxattr(filepath.Join(root, "file"), mappedUid, []byte{1, 0, 0, 0}, 0); err != nil {
		t.Skipf("setxattr: %v", err)
	}
	c := startL(t, root, true)
	f := c.walk(rootFid, "file")
	if list, rc := c.getxattr(f, ""); rc != nil || string(list) != mappedUid+"\x00" {
		t.Errorf("listxattr: %q, %v", list, rc)
	}
}

// Trename and Trenameat move the fids of what they rename; Tunlinkat
// removes a directory only with AT_REMOVEDIR; Tlink makes a hard link.
func TestDotlNames(t *testing.T) {
	_, root := testTree(t)
	c := startL(t, root, false)
	f := c.walk(rootFid, "file")
	sub := c.walk(rootFid, "sub")
	qid := c.getattr(f).Qid

	c.ok("renameat", ninep.Rrenameat, func(fc *ninep.Fcall) error {
		return ninep.PackTrenameat(fc, rootFid, "file", sub, "moved")
	})
	if _, err := os.Stat(filepath.Join(root, "sub", "moved")); err != nil {
		t.Errorf("after renameat: %v", err)
	}
	if a := c.getattr(f); a.Qid != qid {
		t.Errorf("the renamed file's fid: qid %v, want %v", a.Qid, qid)
	}

	c.ok("rename", ninep.Rrename, func(fc *ninep.Fcall) error { return ninep.PackTrename(fc, f, rootFid, "back") })
	if _, err := os.Stat(filepath.Join(root, "back")); err != nil {
		t.Errorf("after rename: %v", err)
	}

	c.ok("link", ninep.Rlink, func(fc *ninep.Fcall) error { return ninep.PackTlink(fc, sub, f, "hard") })
	if a := c.getattr(f); a.Nlink != 2 {
		t.Errorf("after link: nlink %d", a.Nlink)
	}

	c.fails("unlinkat of a directory without AT_REMOVEDIR", unix.EISDIR, func(fc *ninep.Fcall) error {
		return ninep.PackTunlinkat(fc, rootFid, "sub", 0)
	})
	c.fails("unlinkat of a full directory", unix.ENOTEMPTY, func(fc *ninep.Fcall) error {
		return ninep.PackTunlinkat(fc, rootFid, "sub", ninep.ATREMOVEDIR)
	})
	c.ok("unlinkat", ninep.Runlinkat, func(fc *ninep.Fcall) error { return ninep.PackTunlinkat(fc, sub, "hard", 0) })
	c.ok("unlinkat", ninep.Runlinkat, func(fc *ninep.Fcall) error {
		return ninep.PackTunlinkat(fc, rootFid, "sub", ninep.ATREMOVEDIR)
	})
	if _, err := os.Stat(filepath.Join(root, "sub")); !os.IsNotExist(err) {
		t.Errorf("sub after unlinkat: %v", err)
	}
}

// A file that is unlinked while open goes on being read, written, stated
// and changed through its open fid.
func TestDotlUnlinkedOpenFile(t *testing.T) {
	_, root := testTree(t)
	c := startL(t, root, false)
	f := c.lcreate("tmp", ninep.LORDWR, 0640, 0)
	if rc := c.setxattr(c.walk(rootFid, "tmp"), "user.test", "v", 0); rc.Type != ninep.Rclunk {
		t.Fatalf("setxattr: %v", rc)
	}
	c.ok("unlinkat", ninep.Runlinkat, func(fc *ninep.Fcall) error { return ninep.PackTunlinkat(fc, rootFid, "tmp", 0) })

	if v, rc := c.getxattr(f, "user.test"); string(v) != "v" {
		t.Errorf("getxattr: %q, %v", v, rc)
	}
	if v, rc := c.getxattr(f, ""); !bytes.Contains(v, []byte("user.test\x00")) {
		t.Errorf("listxattr: %q, %v", v, rc)
	}
	_, rc := c.getxattr(f, "user.none")
	if rc == nil || rc.Type != ninep.Rlerror || rc.Errornum != ninep.LinuxErrno(errNoAttr) {
		t.Errorf("getxattr of an attribute the file lacks: %v, want ENODATA", rc)
	}

	// Linux's ftruncate asks for the times as well as the size.
	c.write(f, 0, "0123456789")
	c.setattr(f, &ninep.SetAttr{Valid: ninep.SASIZE | ninep.SAMTIME | ninep.SACTIME, Size: 4})
	if a := c.getattr(f); a.Size != 4 || a.Mode != unix.S_IFREG|0640 || a.Nlink != 0 {
		t.Errorf("getattr: size %d, mode %o, nlink %d; want 4, %o, 0", a.Size, a.Mode, a.Nlink, unix.S_IFREG|0640)
	}
	if got := c.read(f, 0, 100); got != "0123" {
		t.Errorf("read: %q", got)
	}

	c.setattr(f, &ninep.SetAttr{
		Valid: ninep.SAMODE | ninep.SAATIME | ninep.SAATIMESET | ninep.SAMTIME | ninep.SAMTIMESET,
		Mode:  0600,
		Atime: ninep.Timespec{Sec: 1000000000, Nsec: 5},
		Mtime: ninep.Timespec{Sec: 1000000001, Nsec: 6},
	})
	a := c.getattr(f)
	if a.Mode != unix.S_IFREG|0600 || a.Atime != (ninep.Timespec{Sec: 1000000000, Nsec: 5}) || a.Mtime != (ninep.Timespec{Sec: 1000000001, Nsec: 6}) {
		t.Errorf("getattr: mode %o, atime %v, mtime %v", a.Mode, a.Atime, a.Mtime)
	}
}

// Tlopen's flags reach the host: O_APPEND writes go to the end, and
// O_TRUNC truncates.
func TestDotlLopenFlags(t *testing.T) {
	_, root := testTree(t)
	c := startL(t, root, false)
	f := c.walk(rootFid, "file")
	c.lopen(f, ninep.LOWRONLY|ninep.LOAPPEND)
	c.write(f, 0, "ab")
	c.write(f, 0, "cd")
	if b, _ := os.ReadFile(filepath.Join(root, "file")); string(b) != "abcd" {
		t.Errorf("after two appends: %q", b)
	}

	g := c.walk(rootFid, "file")
	c.lopen(g, ninep.LORDWR|ninep.LOTRUNC)
	if a := c.getattr(g); a.Size != 0 {
		t.Errorf("after O_TRUNC: size %d", a.Size)
	}
}

// Locks of one fid's open file keep another's from conflicting locks.
func TestDotlLock(t *testing.T) {
	_, root := testTree(t)
	c := startL(t, root, false)
	a, b := c.walk(rootFid, "file"), c.walk(rootFid, "file")
	c.lopen(a, ninep.LORDWR)
	c.lopen(b, ninep.LORDWR)

	lock := func(fid uint32, typ uint8) uint8 {
		t.Helper()
		l := &ninep.Lock{Type: typ, ProcID: fid, ClientID: "test"}
		rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTlock(fc, fid, l) })
		if runtime.GOOS == "darwin" {
			if rc.Type != ninep.Rlerror || rc.Errornum != ninep.LinuxErrno(unix.ENOLCK) {
				t.Fatalf("lock on Darwin: %v, want ENOLCK", rc)
			}
			t.Skip("Darwin has no open file description locks")
		}
		if rc.Type != ninep.Rlock {
			t.Fatalf("lock: %v", rc)
		}
		return rc.LockStatus
	}
	getlock := func(fid uint32, typ uint8) ninep.Lock {
		t.Helper()
		rc := c.ok("getlock", ninep.Rgetlock, func(fc *ninep.Fcall) error {
			return ninep.PackTgetlock(fc, fid, &ninep.Lock{Type: typ, ClientID: "test"})
		})
		return rc.Lock
	}

	if s := lock(a, ninep.LTWRLCK); s != ninep.LSSUCCESS {
		t.Fatalf("first lock: status %d", s)
	}
	if s := lock(b, ninep.LTRDLCK); s != ninep.LSBLOCKED {
		t.Errorf("conflicting lock: status %d, want LSBLOCKED", s)
	}
	if l := getlock(b, ninep.LTRDLCK); l.Type != ninep.LTWRLCK {
		t.Errorf("getlock: %+v, want the write lock", l)
	}
	if s := lock(a, ninep.LTUNLCK); s != ninep.LSSUCCESS {
		t.Errorf("unlock: status %d", s)
	}
	if l := getlock(b, ninep.LTWRLCK); l.Type != ninep.LTUNLCK {
		t.Errorf("getlock after the unlock: %+v", l)
	}
	if s := lock(b, ninep.LTWRLCK); s != ninep.LSSUCCESS {
		t.Errorf("lock after the unlock: status %d", s)
	}
}

// lock sends a Tlock of typ over the whole file, for the process proc of
// the client "test", and returns its status.
func (c *lclient) lock(fid, proc uint32, typ uint8) uint8 {
	c.t.Helper()
	rc := c.ok("lock", ninep.Rlock, func(fc *ninep.Fcall) error {
		return ninep.PackTlock(fc, fid, &ninep.Lock{Type: typ, ProcID: proc, ClientID: "test"})
	})
	return rc.LockStatus
}

// getlock sends a Tgetlock of typ over the whole file, for the process
// proc of the client "test", and returns the type of the lock it answers
// with.
func (c *lclient) getlock(fid, proc uint32, typ uint8) uint8 {
	c.t.Helper()
	rc := c.ok("getlock", ninep.Rgetlock, func(fc *ninep.Fcall) error {
		return ninep.PackTgetlock(fc, fid, &ninep.Lock{Type: typ, ProcID: proc, ClientID: "test"})
	})
	return rc.Lock.Type
}

// A lock belongs to a process of a client, as fcntl(2)'s does on a host,
// and not to a fid. Linux sends an unlock of the whole file for every
// process that closes a file, so a process that shares another's open
// file and never locked it releases nothing. A process's locks through
// two fids do not conflict, and its unlock through either releases both.
// A client's close releases its locks, and a removed file can be locked.
func TestDotlLockOwners(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("Darwin has no open file description locks")
	}
	_, root := testTree(t)
	u := newL(t, root, false)
	c, d := connectL(t, u), connectL(t, u)
	a, b := c.walk(rootFid, "file"), c.walk(rootFid, "file")
	c.lopen(a, ninep.LORDWR)
	c.lopen(b, ninep.LORDWR)
	o := d.walk(rootFid, "file")
	d.lopen(o, ninep.LORDWR)

	status := func(what string, got, want uint8) {
		t.Helper()
		if got != want {
			t.Errorf("%s: status %d, want %d", what, got, want)
		}
	}
	status("lock", c.lock(a, 1, ninep.LTWRLCK), ninep.LSSUCCESS)
	status("another process's unlock", c.lock(a, 2, ninep.LTUNLCK), ninep.LSSUCCESS)
	status("a lock on another connection", d.lock(o, 1, ninep.LTRDLCK), ninep.LSBLOCKED)
	status("the process's lock through another fid", c.lock(b, 1, ninep.LTWRLCK), ninep.LSSUCCESS)
	if typ := c.getlock(b, 1, ninep.LTWRLCK); typ != ninep.LTUNLCK {
		t.Errorf("the process's own getlock: type %d, want LTUNLCK", typ)
	}
	if typ := c.getlock(b, 3, ninep.LTRDLCK); typ != ninep.LTWRLCK {
		t.Errorf("another process's getlock: type %d, want LTWRLCK", typ)
	}
	status("the process's unlock through that fid", c.lock(b, 1, ninep.LTUNLCK), ninep.LSSUCCESS)
	status("a lock on another connection after the unlock", d.lock(o, 1, ninep.LTWRLCK), ninep.LSSUCCESS)

	d.conn.Close()
	for deadline := time.Now().Add(5 * time.Second); c.lock(a, 3, ninep.LTWRLCK) != ninep.LSSUCCESS; {
		if time.Now().After(deadline) {
			t.Fatal("a closed connection's lock still holds")
		}
		time.Sleep(10 * time.Millisecond)
	}

	f := c.lcreate("tmp", ninep.LORDWR, 0640, 0)
	c.ok("unlinkat", ninep.Runlinkat, func(fc *ninep.Fcall) error { return ninep.PackTunlinkat(fc, rootFid, "tmp", 0) })
	status("a lock of a removed file", c.lock(f, 1, ninep.LTWRLCK), ninep.LSSUCCESS)

	// Unlocks of the whole file leave no owner's open file behind, and
	// the closed connection left none.
	c.lock(a, 3, ninep.LTUNLCK)
	c.lock(f, 1, ninep.LTUNLCK)
	u.locksMu.Lock()
	defer u.locksMu.Unlock()
	if len(u.locks) != 1 {
		t.Errorf("the table of locks has %d connections, want 1", len(u.locks))
	}
	for _, held := range u.locks {
		if len(held) != 0 {
			t.Errorf("%d owners' open files left after their unlocks", len(held))
		}
	}
}

func TestDotlStatfsFsync(t *testing.T) {
	_, root := testTree(t)
	c := startL(t, root, false)
	rc := c.ok("statfs", ninep.Rstatfs, func(fc *ninep.Fcall) error { return ninep.PackTstatfs(fc, rootFid) })
	if rc.Statfs.Bsize == 0 || rc.Statfs.Namelen == 0 || rc.Statfs.Blocks == 0 {
		t.Errorf("statfs: %+v", rc.Statfs)
	}

	f := c.walk(rootFid, "file")
	c.fails("fsync of a fid not open", unix.EBADF, func(fc *ninep.Fcall) error { return ninep.PackTfsync(fc, f, 0) })
	c.lopen(f, ninep.LORDWR)
	for _, datasync := range []uint32{0, 1} {
		c.ok("fsync", ninep.Rfsync, func(fc *ninep.Fcall) error { return ninep.PackTfsync(fc, f, datasync) })
	}
}

// A walk that fails at its first name answers with the host's errno.
func TestDotlWalkErrno(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root is not refused by a directory's permissions")
	}
	_, root := testTree(t)
	if err := os.Chmod(filepath.Join(root, "sub"), 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Join(root, "sub"), 0755)

	c := startL(t, root, true)
	sub := c.walk(rootFid, "sub")
	c.fails("walk in a directory without search permission", unix.EACCES, func(fc *ninep.Fcall) error {
		return ninep.PackTwalk(fc, sub, c.fid(), []string{"x"})
	})
}

// A mode attribute gives the type only of a regular file.
func TestClientMode(t *testing.T) {
	for _, tc := range [][3]uint32{
		{unix.S_IFREG | 0600, unix.S_IFLNK | 0777, unix.S_IFLNK | 0777},
		{unix.S_IFREG | 0600, unix.S_IFCHR | 04620, unix.S_IFCHR | 04620},
		{unix.S_IFREG | 0600, unix.S_IFDIR | 0755, unix.S_IFREG | 0755},
		{unix.S_IFREG | 0600, 0644, unix.S_IFREG | 0644},
		{unix.S_IFDIR | 0700, unix.S_IFREG | 0644, unix.S_IFDIR | 0644},
		{unix.S_IFLNK | 0777, unix.S_IFREG | 0600, unix.S_IFLNK | 0600},
	} {
		if got := clientMode(tc[0], tc[1]); got != tc[2] {
			t.Errorf("host %o, attribute %o: %o, want %o", tc[0], tc[1], got, tc[2])
		}
	}
}

func TestUnlistMapped(t *testing.T) {
	list := []byte("user.a\x00user.virtfs.uid\x00security.b\x00user.virtfs.mode\x00")
	if got := unlistMapped(list); !bytes.Equal(got, []byte("user.a\x00security.b\x00")) {
		t.Errorf("got %q", got)
	}
}
