// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package srv

import (
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/lionkov/ninep"
)

// startFsrv starts a file tree server whose root, a directory everyone
// may use, build fills, and attaches fid 1 to it as the current user.
func startFsrv(t *testing.T, build func(root *File, user ninep.User)) *testClient {
	return startTree(t, "9P2000", new(File), nil, build)
}

// startTree starts a file tree server, speaking the dialect ver, whose
// root is root, a directory everyone may use with the operations ops,
// that build fills, and attaches fid 1 to it as the current user.
func startTree(t *testing.T, ver string, root *File, ops interface{}, build func(root *File, user ninep.User)) *testClient {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	if err := root.Add(nil, "/", user, nil, ninep.DMDIR|0777, ops); err != nil {
		t.Fatal(err)
	}
	build(root, user)

	fs := NewFileSrv(root)
	fs.Dotl = true
	if !fs.Start(fs) {
		t.Fatal("Start failed")
	}
	c := connectTestClient(t, &fs.Srv)
	if v := c.negotiate(ver); v != ver {
		t.Fatalf("negotiated %q, want %q", v, ver)
	}
	if rc := c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", uint32(user.Id()), ver != "9P2000")
	}); rc.Type != ninep.Rattach {
		t.Fatalf("got %v, want Rattach", rc)
	}
	return c
}

func addFile(t *testing.T, dir *File, name string, user ninep.User, mode uint32, ops interface{}) *File {
	t.Helper()
	f := new(File)
	if err := f.Add(dir, name, user, nil, mode, ops); err != nil {
		t.Fatal(err)
	}
	return f
}

// A walk does not enter a directory the user may not search.
func TestFsrvWalkChecksExec(t *testing.T) {
	c := startFsrv(t, func(root *File, user ninep.User) {
		private := addFile(t, root, "private", nil, ninep.DMDIR|0700, nil) // owned by no one
		addFile(t, private, "x", user, 0666, nil)
	})

	c.walk(1, 2, "private")
	if rc := c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTwalk(fc, 2, 3, []string{"x"})
	}); rc.Type != ninep.Rerror || rc.Error != "permission denied" {
		t.Errorf("walk into a directory without search permission: got %v", rc)
	}
	if rc := c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTwalk(fc, 1, 3, []string{"private", "x"})
	}); rc.Type != ninep.Rwalk || len(rc.Wqid) != 1 {
		t.Errorf("walk private/x: got %v, want Rwalk with one qid", rc)
	}
}

type refuseClunk struct{}

func (refuseClunk) Clunk(*FFid) error { return Eperm }

// A clunk the file refuses is answered with the error alone, and the fid
// is gone.
func TestFsrvClunkError(t *testing.T) {
	c := startFsrv(t, func(root *File, user ninep.User) {
		addFile(t, root, "f", user, 0666, refuseClunk{})
	})

	for i := 0; i < 20; i++ {
		c.walk(1, 2, "f")
		if rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 2) }); rc.Type != ninep.Rerror {
			t.Fatalf("clunk refused by the file: got %v, want Rerror", rc)
		}
	}
}

// A fid opened OEXEC is open for reading, and a write to it is refused.
func TestFsrvExecFidRefusesWrite(t *testing.T) {
	var x *treeFile
	c := startFsrv(t, func(root *File, user ninep.User) {
		x = newTreeFile(t, root, "x", user, 0777)
	})

	c.walk(1, 2, "x")
	c.ok("open", ninep.Ropen, func(fc *ninep.Fcall) error { return ninep.PackTopen(fc, 2, ninep.OEXEC) })
	if rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTwrite(fc, 2, 0, 5, []byte("hello")) }); rc.Type != ninep.Rerror {
		t.Errorf("write to a fid opened OEXEC: got %v, want Rerror", rc)
	}
	c.ok("read", ninep.Rread, func(fc *ninep.Fcall) error { return ninep.PackTread(fc, 2, 0, 100) })
	x.Lock()
	defer x.Unlock()
	if len(x.data) != 0 {
		t.Errorf("the file holds %q", x.data)
	}
}

// A directory's listing leaves out a file whose name no message can
// carry, and lists the rest.
func TestFsrvListsNoLongName(t *testing.T) {
	build := func(root *File, user ninep.User) {
		addFile(t, root, strings.Repeat("x", ninep.MAXSTR+1), user, 0644, nil)
		addFile(t, root, "short", user, 0644, nil)
	}

	c := startFsrv(t, build)
	c.walk(1, 2)
	c.ok("open", ninep.Ropen, func(fc *ninep.Fcall) error { return ninep.PackTopen(fc, 2, ninep.OREAD) })
	var names []string
	for off := uint64(0); ; {
		rc := c.ok("read", ninep.Rread, func(fc *ninep.Fcall) error { return ninep.PackTread(fc, 2, off, 4096) })
		if len(rc.Data) == 0 {
			break
		}
		off += uint64(len(rc.Data))
		for b := rc.Data; len(b) > 0; {
			d, rest, _, err := ninep.UnpackDir(b, false)
			if err != nil {
				t.Fatalf("9P2000 listing: %v", err)
			}
			names = append(names, d.Name)
			b = rest
		}
	}
	if len(names) != 1 || names[0] != "short" {
		t.Errorf("9P2000 listing: %.20q", names)
	}

	c = startTree(t, "9P2000.L", new(File), nil, build)
	c.walk(1, 2)
	c.ok("lopen", ninep.Rlopen, func(fc *ninep.Fcall) error { return ninep.PackTlopen(fc, 2, ninep.LORDONLY) })
	rc := c.ok("readdir", ninep.Rreaddir, func(fc *ninep.Fcall) error { return ninep.PackTreaddir(fc, 2, 0, 4096) })
	names = nil
	for _, d := range unpackDirents(t, rc.Data) {
		names = append(names, d.Name)
	}
	if !equalNames(names, []string{".", "..", "short"}) {
		t.Errorf("9P2000.L listing: %.20q", names)
	}
}

// treeFile is a file of the tree the 9P2000.L tests serve. It can be
// created in, removed, read and written, and a wstat changes it; it
// counts the wstats.
type treeFile struct {
	File
	data   []byte
	wstats int
}

func newTreeFile(t *testing.T, dir *File, name string, user ninep.User, mode uint32) *treeFile {
	t.Helper()
	f := new(treeFile)
	if err := f.Add(dir, name, user, nil, mode, f); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *treeFile) Create(fid *FFid, name string, perm uint32) (*File, error) {
	nf := new(treeFile)
	if err := nf.Add(&f.File, name, fid.Fid.User, nil, perm, nf); err != nil {
		return nil, err
	}
	return &nf.File, nil
}

func (f *treeFile) Remove(*FFid) error { return nil }

func (f *treeFile) Read(fid *FFid, buf []byte, offset uint64) (int, error) {
	f.Lock()
	defer f.Unlock()
	if offset >= uint64(len(f.data)) {
		return 0, nil
	}
	return copy(buf, f.data[offset:]), nil
}

func (f *treeFile) Write(fid *FFid, data []byte, offset uint64) (int, error) {
	f.Lock()
	defer f.Unlock()
	if end := offset + uint64(len(data)); end > uint64(len(f.data)) {
		f.data = append(f.data, make([]byte, end-uint64(len(f.data)))...)
	}
	f.Length = uint64(len(f.data))
	return copy(f.data[offset:], data), nil
}

func (f *treeFile) Wstat(fid *FFid, d *ninep.Dir) error {
	if d.Name != "" {
		if err := f.Rename(d.Name); err != nil {
			return err
		}
	}

	f.Lock()
	defer f.Unlock()
	f.wstats++
	if d.Mode != ^uint32(0) {
		f.Mode = d.Mode
	}
	if d.Uidnum != ninep.NOUID {
		f.Uidnum = d.Uidnum
	}
	if d.Gidnum != ninep.NOUID {
		f.Gidnum = d.Gidnum
	}
	if d.Length != ^uint64(0) {
		f.data = f.data[:d.Length]
		f.Length = d.Length
	}
	if d.Atime != ^uint32(0) {
		f.Atime = d.Atime
	}
	if d.Mtime != ^uint32(0) {
		f.Mtime = d.Mtime
	}
	return nil
}

func (c *testClient) getattr(fid uint32) *ninep.Attr {
	c.t.Helper()
	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTgetattr(fc, fid, ninep.GAALL) })
	if rc.Type != ninep.Rgetattr {
		c.t.Fatalf("getattr: got %v", rc)
	}
	return &rc.Attr
}

// ok sends a request that must be answered with an rtype.
func (c *testClient) ok(what string, rtype uint8, pack func(*ninep.Fcall) error) *ninep.Fcall {
	c.t.Helper()
	rc := c.rpc(pack)
	if rc.Type != rtype {
		c.t.Fatalf("%s: got %v", what, rc)
	}
	return rc
}

// A file tree serves 9P2000.L: files are made, read, written, listed and
// changed through the same file operations as in 9P2000.
func TestFsrvDotl(t *testing.T) {
	root := new(treeFile)
	var dev *File
	c := startTree(t, "9P2000.L", &root.File, root, func(dir *File, user ninep.User) {
		dev = &newTreeFile(t, dir, "dev", user, ninep.DMDEVICE|0600).File
		dev.Ext = "c 1 3"
	})

	c.walk(1, 2)
	c.ok("lcreate", ninep.Rlcreate, func(fc *ninep.Fcall) error {
		return ninep.PackTlcreate(fc, 2, "f", ninep.LORDWR, ninep.SIFREG|0640, 0)
	})
	c.ok("write", ninep.Rwrite, func(fc *ninep.Fcall) error { return ninep.PackTwrite(fc, 2, 0, 5, []byte("hello")) })
	if rc := c.ok("read", ninep.Rread, func(fc *ninep.Fcall) error { return ninep.PackTread(fc, 2, 0, 100) }); string(rc.Data) != "hello" {
		t.Errorf("read back %q", rc.Data)
	}
	c.ok("mkdir", ninep.Rmkdir, func(fc *ninep.Fcall) error { return ninep.PackTmkdir(fc, 1, "d", 0755, 0) })

	user := ninep.OsUsers.Uid2User(os.Geteuid())
	for _, tc := range []struct {
		name string
		mode uint32
		rdev uint64
	}{
		{"f", ninep.SIFREG | 0640, 0},
		{"d", ninep.SIFDIR | 0755, 0},
		{"dev", ninep.SIFCHR | 0600, ninep.LinuxDev(1, 3)},
	} {
		c.walk(1, 3, tc.name)
		a := c.getattr(3)
		if a.Mode != tc.mode || a.Uid != uint32(user.Id()) || a.Rdev != tc.rdev || a.Nlink != 1 {
			t.Errorf("%s: mode %#o, uid %d, rdev %#x, nlink %d", tc.name, a.Mode, a.Uid, a.Rdev, a.Nlink)
		}
		c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 3) })
	}
	if a := c.getattr(2); a.Size != 5 {
		t.Errorf("size %d after the write", a.Size)
	}

	c.walk(1, 3)
	c.ok("lopen", ninep.Rlopen, func(fc *ninep.Fcall) error { return ninep.PackTlopen(fc, 3, ninep.LORDONLY) })
	rc := c.ok("readdir", ninep.Rreaddir, func(fc *ninep.Fcall) error { return ninep.PackTreaddir(fc, 3, 0, 4096) })
	ents := unpackDirents(t, rc.Data)
	var names []string
	for i, e := range ents {
		names = append(names, e.Name)
		if e.Offset != uint64(i+1) {
			t.Errorf("entry %q: offset %d, want %d", e.Name, e.Offset, i+1)
		}
	}
	if want := []string{".", "..", "dev", "f", "d"}; !equalNames(names, want) {
		t.Fatalf("names %q, want %q", names, want)
	}
	if ents[1].Qid != ents[0].Qid || ents[0].Type != ninep.DTDIR || ents[3].Type != ninep.DTREG ||
		ents[2].Type != ninep.DTCHR || ents[4].Type != ninep.DTDIR {
		t.Errorf("entries %v", ents)
	}
	rc = c.ok("readdir", ninep.Rreaddir, func(fc *ninep.Fcall) error { return ninep.PackTreaddir(fc, 3, ents[2].Offset, 4096) })
	if rest := unpackDirents(t, rc.Data); len(rest) != 2 || rest[0] != ents[3] {
		t.Errorf("resumed at %d: %v", ents[2].Offset, rest)
	}
}

// Tsetattr reaches the file's FWstatOp as a Twstat; a change of ctime
// alone does not.
// An owner or group that the server does not know reaches a 9P2000.L
// client as 65534, the id Linux shows for one it cannot map. ~0, which
// is 9P2000.u's "none", is an invalid id to Linux, which would refuse
// every change to the file.
func TestFsrvDotlUnknownIds(t *testing.T) {
	c := startTree(t, "9P2000.L", new(File), nil, func(root *File, user ninep.User) {
		addFile(t, root, "orphan", nil, 0644, nil)
	})
	if a := c.getattr(1); a.Gid != 65534 {
		t.Errorf("root: gid %d, want 65534", a.Gid)
	}
	c.walk(1, 2, "orphan")
	if a := c.getattr(2); a.Uid != 65534 || a.Gid != 65534 {
		t.Errorf("orphan: uid %d, gid %d; want 65534, 65534", a.Uid, a.Gid)
	}
}

func TestFsrvDotlSetattr(t *testing.T) {
	root := new(treeFile)
	var f *treeFile
	c := startTree(t, "9P2000.L", &root.File, root, func(dir *File, user ninep.User) {
		f = newTreeFile(t, dir, "f", user, ninep.DMSETUID|0644)
		f.data = []byte("contents")
		f.Length = 8
	})
	c.walk(1, 2, "f")

	mtime := ninep.Timespec{Sec: 1000000000}
	c.ok("setattr", ninep.Rsetattr, func(fc *ninep.Fcall) error {
		return ninep.PackTsetattr(fc, 2, &ninep.SetAttr{
			Valid: ninep.SAMODE | ninep.SAUID | ninep.SASIZE | ninep.SAMTIME | ninep.SAMTIMESET,
			Mode:  0600, Uid: 54321, Size: 2, Mtime: mtime,
		})
	})
	a := c.getattr(2)
	if a.Mode != ninep.SIFREG|0600 || a.Uid != 54321 || a.Size != 2 || a.Mtime != mtime {
		t.Errorf("after setattr: mode %#o, uid %d, size %d, mtime %v", a.Mode, a.Uid, a.Size, a.Mtime)
	}

	wstats := f.wstats
	c.ok("setattr of ctime", ninep.Rsetattr, func(fc *ninep.Fcall) error {
		return ninep.PackTsetattr(fc, 2, &ninep.SetAttr{Valid: ninep.SACTIME})
	})
	if f.wstats != wstats {
		t.Errorf("a change of ctime alone reached the file's Wstat")
	}
}

// Renames stay in their directory; Tunlinkat removes a directory only
// with AT_REMOVEDIR and an empty one only.
func TestFsrvDotlNames(t *testing.T) {
	root := new(treeFile)
	c := startTree(t, "9P2000.L", &root.File, root, func(dir *File, user ninep.User) {
		newTreeFile(t, dir, "f", user, 0644)
		d := newTreeFile(t, dir, "d", user, ninep.DMDIR|0777)
		newTreeFile(t, &d.File, "inner", user, 0644)
		newTreeFile(t, dir, "empty", user, ninep.DMDIR|0777)
	})
	c.walk(1, 2, "f")
	c.walk(1, 3, "d")

	c.ok("rename", ninep.Rrename, func(fc *ninep.Fcall) error { return ninep.PackTrename(fc, 2, 1, "g") })
	wantRlerror(t, "rename to another directory", c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTrename(fc, 2, 3, "g")
	}), ninep.EXDEV)
	wantRlerror(t, "renameat to another directory", c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTrenameat(fc, 1, "g", 3, "h")
	}), ninep.EXDEV)
	wantRlerror(t, "renameat onto a name in use", c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTrenameat(fc, 1, "g", 1, "d")
	}), ninep.EEXIST)
	c.ok("renameat", ninep.Rrenameat, func(fc *ninep.Fcall) error { return ninep.PackTrenameat(fc, 1, "g", 1, "h") })
	if d := c.getattr(2); d.Qid.Type != ninep.QTFILE {
		t.Errorf("the renamed file's fid: %v", d.Qid)
	}

	for _, tc := range []struct {
		name  string
		flags uint32
		errno uint32
	}{
		{"nonexistent", 0, ninep.ENOENT},
		{"empty", 0, ninep.EISDIR},
		{"h", ninep.ATREMOVEDIR, ninep.ENOTDIR},
		{"d", ninep.ATREMOVEDIR, ninep.ENOTEMPTY},
	} {
		wantRlerror(t, "unlinkat "+tc.name, c.rpc(func(fc *ninep.Fcall) error {
			return ninep.PackTunlinkat(fc, 1, tc.name, tc.flags)
		}), tc.errno)
	}
	c.ok("unlinkat", ninep.Runlinkat, func(fc *ninep.Fcall) error { return ninep.PackTunlinkat(fc, 1, "h", 0) })
	c.ok("unlinkat", ninep.Runlinkat, func(fc *ninep.Fcall) error {
		return ninep.PackTunlinkat(fc, 1, "empty", ninep.ATREMOVEDIR)
	})
	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTwalk(fc, 1, 4, []string{"h"}) })
	wantRlerror(t, "walk to the unlinked file", rc, ninep.ENOENT)
}

// What a file tree does not have it refuses with Linux's errnos.
func TestFsrvDotlRefusals(t *testing.T) {
	root := new(treeFile)
	c := startTree(t, "9P2000.L", &root.File, root, func(dir *File, user ninep.User) {
		newTreeFile(t, dir, "f", user, 0644)
		l := newTreeFile(t, dir, "l", user, ninep.DMSYMLINK|0777)
		l.Ext = "f"
		newTreeFile(t, dir, "private", nil, 0600)
	})
	c.walk(1, 2, "f")

	for _, tc := range []struct {
		what  string
		errno uint32
		pack  func(*ninep.Fcall) error
	}{
		{"symlink", ninep.EPERM, func(fc *ninep.Fcall) error { return ninep.PackTsymlink(fc, 1, "s", "f", 0) }},
		{"mknod", ninep.EPERM, func(fc *ninep.Fcall) error { return ninep.PackTmknod(fc, 1, "n", ninep.SIFIFO|0600, 0, 0, 0) }},
		{"link", ninep.EPERM, func(fc *ninep.Fcall) error { return ninep.PackTlink(fc, 1, 2, "hard") }},
		{"xattrwalk", ninep.EOPNOTSUPP, func(fc *ninep.Fcall) error { return ninep.PackTxattrwalk(fc, 2, 5, "user.x") }},
		{"xattrcreate", ninep.EOPNOTSUPP, func(fc *ninep.Fcall) error { return ninep.PackTxattrcreate(fc, 2, "user.x", 1, 0) }},
		{"readlink of a file", ninep.EINVAL, func(fc *ninep.Fcall) error { return ninep.PackTreadlink(fc, 2) }},
	} {
		wantRlerror(t, tc.what, c.rpc(tc.pack), tc.errno)
	}

	c.walk(1, 3, "private")
	wantRlerror(t, "lopen without permission", c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTlopen(fc, 3, ninep.LORDONLY)
	}), ninep.EPERM)

	c.ok("lopen", ninep.Rlopen, func(fc *ninep.Fcall) error { return ninep.PackTlopen(fc, 2, ninep.LORDWR) })
	wantRlerror(t, "lock", c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTlock(fc, 2, &ninep.Lock{Type: ninep.LTWRLCK})
	}), ninep.ENOLCK)
	c.ok("fsync", ninep.Rfsync, func(fc *ninep.Fcall) error { return ninep.PackTfsync(fc, 2, 0) })
	if rc := c.ok("statfs", ninep.Rstatfs, func(fc *ninep.Fcall) error { return ninep.PackTstatfs(fc, 1) }); rc.Statfs.Type != v9fsMagic {
		t.Errorf("statfs: %+v", rc.Statfs)
	}

	c.walk(1, 4, "l")
	if rc := c.ok("readlink", ninep.Rreadlink, func(fc *ninep.Fcall) error { return ninep.PackTreadlink(fc, 4) }); rc.Target != "f" {
		t.Errorf("readlink: %q", rc.Target)
	}
}

func unpackDirents(t *testing.T, b []byte) []ninep.Dirent {
	t.Helper()
	var ents []ninep.Dirent
	for len(b) > 0 {
		d, rest, err := ninep.UnpackDirent(b)
		if err != nil {
			t.Fatalf("UnpackDirent: %v", err)
		}
		ents = append(ents, *d)
		b = rest
	}
	return ents
}

// equalNames reports whether a and b hold the same names, in any order.
func equalNames(a, b []string) bool {
	a = append([]string(nil), a...)
	b = append([]string(nil), b...)
	sort.Strings(a)
	sort.Strings(b)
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

// A remove or a rename needs write permission in the directory, in either
// dialect.
func TestFsrvRemoveRenameNeedWrite(t *testing.T) {
	build := func(dir *File, user ninep.User) {
		ro := newTreeFile(t, dir, "ro", user, ninep.DMDIR|0555)
		newTreeFile(t, &ro.File, "f", user, 0666)
	}

	c := startFsrv(t, build)
	c.walk(1, 2, "ro", "f")
	d := ninep.NewWstatDir()
	d.Name = "g"
	if rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTwstat(fc, 2, d, false) }); rc.Type != ninep.Rerror {
		t.Errorf("rename in a read-only directory: got %v", rc)
	}
	if rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTremove(fc, 2) }); rc.Type != ninep.Rerror {
		t.Errorf("remove in a read-only directory: got %v", rc)
	}

	root := new(treeFile)
	c = startTree(t, "9P2000.L", &root.File, root, build)
	c.walk(1, 2, "ro")
	wantRlerror(t, "renameat in a read-only directory", c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTrenameat(fc, 2, "f", 2, "g")
	}), ninep.EPERM)
	wantRlerror(t, "unlinkat in a read-only directory", c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTunlinkat(fc, 2, "f", 0)
	}), ninep.EPERM)
}
