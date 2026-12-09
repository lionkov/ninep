// Copyright 2012 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/lionkov/ninep"
	"github.com/lionkov/ninep/clnt"
)

// testTree makes a directory holding "outside", a file a client must not
// reach, and "root", the tree the server exports, holding the directory
// "sub" and the file "file". It returns the directory and the root.
func testTree(t *testing.T) (dir, root string) {
	dir = t.TempDir()
	root = filepath.Join(dir, "root")
	for _, d := range []string{root, filepath.Join(root, "sub")} {
		if err := os.Mkdir(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(dir, "outside"), filepath.Join(root, "file")} {
		if err := os.WriteFile(f, nil, 0644); err != nil {
			t.Fatal(err)
		}
	}

	return dir, root
}

// connect starts a server exporting root and connects a client to it,
// speaking 9P2000.u if dotu is true.
func connect(t *testing.T, root string, dotu ...bool) (*clnt.Clnt, ninep.User) {
	return connectUfs(t, &Ufs{Root: root}, len(dotu) > 0 && dotu[0])
}

// connectUfs starts u and connects a client to it, speaking 9P2000.u if
// dotu is true.
func connectUfs(t *testing.T, u *Ufs, dotu bool) (*clnt.Clnt, ninep.User) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	u.Id = "ufs"
	u.Dotu = dotu
	if !u.Start(u) {
		t.Fatal("Start failed")
	}

	sconn, cconn := net.Pipe()
	u.NewConn(sconn)
	c, err := clnt.Connect(cconn, 8192+ninep.IOHDRSZ, u.Dotu)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(c.Unmount)

	return c, user
}

func attach(t *testing.T, c *clnt.Clnt, user ninep.User, aname string) *clnt.Fid {
	fid, err := c.Attach(nil, user, aname)
	if err != nil {
		t.Fatalf("Attach %q: %v", aname, err)
	}
	return fid
}

// ".." at the root of the attached tree stays at the root.
func TestWalkDotDotStaysInTree(t *testing.T) {
	_, root := testTree(t)
	c, user := connect(t, root)
	rootfid := attach(t, c, user, "")

	names := []string{"..", "sub", "..", ".."}
	qids, err := c.Walk(rootfid, c.FidAlloc(), names)
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if len(qids) != len(names) {
		t.Fatalf("walk %q stopped after %d names", names, len(qids))
	}
	for i, q := range []int{0, 2, 3} {
		if qids[q] != rootfid.Qid {
			t.Errorf("step %d: qid %v, want the root's %v", i, qids[q], rootfid.Qid)
		}
	}

	qids, err = c.Walk(rootfid, c.FidAlloc(), []string{"..", "outside"})
	if err == nil && len(qids) == 2 {
		t.Errorf("walked to a file outside the tree")
	}
}

// An attach name cannot climb out of the tree.
func TestAttachNameStaysInTree(t *testing.T) {
	_, root := testTree(t)
	c, user := connect(t, root)
	want := attach(t, c, user, "").Qid

	for _, aname := range []string{"..", "../..", "/../sub/../.."} {
		if fid := attach(t, c, user, aname); fid.Qid != want {
			t.Errorf("attach %q: qid %v, want the root's %v", aname, fid.Qid, want)
		}
	}
}

// An absolute name in a Twstat renames within the tree, whatever its
// ".." elements.
func TestRenameAbsoluteStaysInTree(t *testing.T) {
	dir, root := testTree(t)
	c, user := connect(t, root)
	rootfid := attach(t, c, user, "")

	fid := c.FidAlloc()
	if _, err := c.Walk(rootfid, fid, []string{"file"}); err != nil {
		t.Fatalf("Walk: %v", err)
	}

	d := ninep.NewWstatDir()
	d.Name = "/../moved"
	if err := c.Wstat(fid, d); err != nil {
		t.Fatalf("Wstat: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "moved")); err == nil {
		t.Errorf("the file was moved out of the tree")
	}
	if _, err := os.Stat(filepath.Join(root, "moved")); err != nil {
		t.Errorf("the file is not at the tree's /moved: %v", err)
	}
}

// A walk that stops short, with newfid the same as fid, leaves fid where
// it was.
func TestShortWalkLeavesFid(t *testing.T) {
	_, root := testTree(t)
	c, user := connect(t, root)
	rootfid := attach(t, c, user, "")

	qids, err := c.Walk(rootfid, rootfid, []string{"file", "nonexistent"})
	if err != nil || len(qids) != 1 {
		t.Fatalf("walk file/nonexistent: got %v, %v; want one qid", qids, err)
	}

	if qids, err := c.Walk(rootfid, c.FidAlloc(), []string{"sub"}); err != nil || len(qids) != 1 {
		t.Errorf("walk sub from the root fid afterwards: got %v, %v", qids, err)
	}
}

// A failure's errno reaches a 9P2000.u client, not EIO.
func TestErrnoReachesClient(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root is not refused by a directory's permissions")
	}

	_, root := testTree(t)
	ro := filepath.Join(root, "ro")
	if err := os.Mkdir(ro, 0555); err != nil {
		t.Fatal(err)
	}
	c, user := connect(t, root, true)
	if !c.Dotu {
		t.Fatal("did not negotiate 9P2000.u")
	}
	rootfid := attach(t, c, user, "")

	fid := c.FidAlloc()
	if _, err := c.Walk(rootfid, fid, []string{"ro"}); err != nil {
		t.Fatalf("Walk: %v", err)
	}
	err := c.Create(fid, "file", 0644, ninep.OWRITE, "")
	if e, ok := err.(*ninep.Error); !ok || e.Errornum != ninep.EACCES {
		t.Fatalf("create in a read-only directory: got %v, want errno %d", err, ninep.EACCES)
	}
}

// A rename moves every fid that names the file, or a file below it, with
// it: a fid stands for a file, not for a name.
func TestRenameMovesFids(t *testing.T) {
	_, root := testTree(t)
	if err := os.WriteFile(filepath.Join(root, "sub", "f"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	c, user := connect(t, root)
	rootfid := attach(t, c, user, "")

	walk := func(names ...string) *clnt.Fid {
		t.Helper()
		fid := c.FidAlloc()
		if _, err := c.Walk(rootfid, fid, names); err != nil {
			t.Fatalf("Walk %q: %v", names, err)
		}
		return fid
	}
	renamed, other, below := walk("sub"), walk("sub"), walk("sub", "f")

	d := ninep.NewWstatDir()
	d.Name = "moved"
	if err := c.Wstat(renamed, d); err != nil {
		t.Fatalf("Wstat: %v", err)
	}

	for _, f := range []struct {
		fid  *clnt.Fid
		want string
	}{{renamed, "moved"}, {other, "moved"}, {below, "f"}} {
		d, err := c.Stat(f.fid)
		if err != nil {
			t.Errorf("stat of %q after the rename: %v", f.want, err)
		} else if d.Name != f.want {
			t.Errorf("stat after the rename: name %q, want %q", d.Name, f.want)
		}
	}

	if _, err := c.Walk(other, c.FidAlloc(), []string{"f"}); err != nil {
		t.Errorf("walk from another fid of the renamed directory: %v", err)
	}
}

// An open file can be written and read after it is removed: the server
// uses the open file, not its path.
func TestRemovedOpenFile(t *testing.T) {
	_, root := testTree(t)
	c, user := connect(t, root)
	rootfid := attach(t, c, user, "")

	fid, gone := c.FidAlloc(), c.FidAlloc()
	for _, f := range []*clnt.Fid{fid, gone} {
		if _, err := c.Walk(rootfid, f, []string{"file"}); err != nil {
			t.Fatalf("Walk: %v", err)
		}
	}
	if err := c.Open(fid, ninep.ORDWR); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := c.Remove(gone); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	data := []byte("still here")
	if n, err := c.Write(fid, data, 0); err != nil || n != len(data) {
		t.Fatalf("write after the remove: %d, %v", n, err)
	}
	if b, err := c.Read(fid, 0, uint32(len(data))); err != nil || string(b) != string(data) {
		t.Errorf("read after the remove: %q, %v; want %q", b, err, data)
	}

	// The 9P2000.u kernel client truncates with a Twstat of the length
	// on the open fid.
	d := ninep.NewWstatDir()
	d.Length, d.Mtime, d.Mode = 5, 1000000000, 0600
	if err := c.Wstat(fid, d); err != nil {
		t.Fatalf("Wstat after the remove: %v", err)
	}
	if d, err := c.Stat(fid); err != nil || d.Length != 5 || d.Mtime != 1000000000 || d.Mode&0777 != 0600 {
		t.Errorf("Stat after the Wstat: %v, %v; want length 5, mtime 1000000000, mode 0600", d, err)
	}
}
