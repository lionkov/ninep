// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/lionkov/ninep"
	"github.com/lionkov/ninep/clnt"
	"golang.org/x/sys/unix"
)

// The tests of the mapped model in 9P2000 and 9P2000.u, and of what
// 9P2000.u makes under passthrough.

// create walks a new fid to rootfid and creates name in it, which the fid
// then stands for.
func create(t *testing.T, c *clnt.Clnt, rootfid *clnt.Fid, name string, perm uint32, ext string) *clnt.Fid {
	t.Helper()
	fid := c.FidAlloc()
	if _, err := c.Walk(rootfid, fid, nil); err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if err := c.Create(fid, name, perm, ninep.OREAD, ext); err != nil {
		t.Fatalf("Create %s: %v", name, err)
	}
	return fid
}

func walkTo(t *testing.T, c *clnt.Clnt, rootfid *clnt.Fid, name string) *clnt.Fid {
	t.Helper()
	fid := c.FidAlloc()
	if _, err := c.Walk(rootfid, fid, []string{name}); err != nil {
		t.Fatalf("Walk %s: %v", name, err)
	}
	return fid
}

// A 9P2000 Tcreate under the mapped model records the attaching user's
// uid, the user's primary group and the mode asked for, and makes a file
// of the server's.
func TestMappedCreate(t *testing.T) {
	_, root := testTree(t)
	c, usr := connect(t, root)
	rootfid := attach(t, c, usr, "")
	gid := uint64(usr.Groups()[0].Id())

	for _, tc := range []struct {
		name     string
		perm     uint32
		mode     uint64 // the attribute's
		hostMode uint32
	}{
		{"f", 0640, unix.S_IFREG | 0640, unix.S_IFREG | 0600},
		{"d", ninep.DMDIR | 0750, unix.S_IFDIR | 0750, unix.S_IFDIR | 0700},
	} {
		fid := create(t, c, rootfid, tc.name, tc.perm, "")
		p := filepath.Join(root, tc.name)
		if m := hostMode(t, p); m != tc.hostMode {
			t.Errorf("%s: host mode %o, want %o", tc.name, m, tc.hostMode)
		}
		if uid := hostXattr(t, p, mappedUid); uid != uint64(usr.Id()) {
			t.Errorf("%s: uid %d, want %d", tc.name, uid, usr.Id())
		}
		if g := hostXattr(t, p, mappedGid); g != gid {
			t.Errorf("%s: gid %d, want %d", tc.name, g, gid)
		}
		if m := hostXattr(t, p, mappedMode); m != tc.mode {
			t.Errorf("%s: mode attribute %o, want %o", tc.name, m, tc.mode)
		}

		d, err := c.Stat(fid)
		if err != nil {
			t.Fatalf("Stat %s: %v", tc.name, err)
		}
		if d.Mode != tc.perm || d.Uid != usr.Name() {
			t.Errorf("%s: stat mode %o, uid %q; want %o, %q", tc.name, d.Mode, d.Uid, tc.perm, usr.Name())
		}
	}
}

// A 9P2000.u Twstat under the mapped model changes the attributes, not the
// host file, and a Tstat reports them, even an owner the user pool does
// not know. Times are the host file's.
func TestMappedWstat(t *testing.T) {
	const unknown = 54321
	if _, err := user.LookupId(strconv.Itoa(unknown)); err == nil {
		t.Skipf("uid %d is a user's", unknown)
	}

	_, root := testTree(t)
	c, usr := connect(t, root, true)
	fid := walkTo(t, c, attach(t, c, usr, ""), "file")

	d := ninep.NewWstatDir()
	d.Mode = ninep.DMSETUID | 0604
	d.Uidnum = unknown
	d.Gidnum = unknown + 1
	d.Mtime = 1000000000
	if err := c.Wstat(fid, d); err != nil {
		t.Fatalf("Wstat: %v", err)
	}

	st, err := c.Stat(fid)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if st.Mode != ninep.DMSETUID|0604 || st.Uidnum != unknown || st.Uid != "none" ||
		st.Gidnum != unknown+1 || st.Mtime != 1000000000 {
		t.Errorf("stat: mode %o, uid %q %d, gid %d, mtime %d", st.Mode, st.Uid, st.Uidnum, st.Gidnum, st.Mtime)
	}

	fi, err := os.Lstat(filepath.Join(root, "file"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode() != 0644 || fi.ModTime().Unix() != 1000000000 {
		t.Errorf("host file: mode %v, mtime %v", fi.Mode(), fi.ModTime())
	}
}

// A 9P2000.u symlink or special file under the mapped model is a regular
// file whose attributes give its type and device number; a symlink's
// file holds its target.
func TestMappedSpecial(t *testing.T) {
	_, root := testTree(t)
	c, usr := connect(t, root, true)
	rootfid := attach(t, c, usr, "")

	for _, tc := range []struct {
		name string
		perm uint32
		ext  string
	}{
		{"l", ninep.DMSYMLINK | 0777, "some/target"},
		{"c", ninep.DMDEVICE | 0620, "c 1 3"},
		{"b", ninep.DMDEVICE | 0660, "b 259 65536"},
		{"p", ninep.DMNAMEDPIPE | 0644, ""},
		{"s", ninep.DMSOCKET | 0644, ""},
	} {
		fid := create(t, c, rootfid, tc.name, tc.perm, tc.ext)
		d, err := c.Stat(fid)
		if err != nil {
			t.Fatalf("Stat %s: %v", tc.name, err)
		}
		if d.Mode != tc.perm || d.Ext != tc.ext {
			t.Errorf("%s: stat mode %o, ext %q; want %o, %q", tc.name, d.Mode, d.Ext, tc.perm, tc.ext)
		}
		if m := hostMode(t, filepath.Join(root, tc.name)); m != unix.S_IFREG|0600 {
			t.Errorf("%s: host mode %o, want a regular file 0600", tc.name, m)
		}
		if _, err := c.Read(fid, 0, 1); err == nil {
			t.Errorf("%s: read a special file Tcreate made", tc.name)
		}
	}

	if b, _ := os.ReadFile(filepath.Join(root, "l")); string(b) != "some/target" {
		t.Errorf("the symlink's file holds %q", b)
	}
}

// Under passthrough a 9P2000.u Tcreate makes the host's symlinks, pipes,
// hard links and, with the privilege, devices.
func TestPassthroughSpecial(t *testing.T) {
	_, root := testTree(t)
	c, usr := connectUfs(t, &Ufs{Root: root, Passthrough: true}, true)
	rootfid := attach(t, c, usr, "")

	create(t, c, rootfid, "l", ninep.DMSYMLINK|0777, "file")
	if target, err := os.Readlink(filepath.Join(root, "l")); err != nil || target != "file" {
		t.Errorf("symlink: %q, %v", target, err)
	}

	create(t, c, rootfid, "p", ninep.DMNAMEDPIPE|0640, "")
	if m := hostMode(t, filepath.Join(root, "p")); m != unix.S_IFIFO|0640 {
		t.Errorf("pipe: host mode %o", m)
	}

	file := walkTo(t, c, rootfid, "file")
	create(t, c, rootfid, "hard", ninep.DMLINK, strconv.FormatUint(uint64(file.Fid), 10))
	if fi, err := os.Stat(filepath.Join(root, "hard")); err != nil || !os.SameFile(fi, mustStat(t, filepath.Join(root, "file"))) {
		t.Errorf("hard link: %v, %v", fi, err)
	}

	fid := c.FidAlloc()
	if _, err := c.Walk(rootfid, fid, nil); err != nil {
		t.Fatal(err)
	}
	err := c.Create(fid, "c", ninep.DMDEVICE|0600, ninep.OREAD, "c 1 3")
	if os.Geteuid() != 0 {
		if e, ok := err.(*ninep.Error); !ok || e.Errornum != ninep.EPERM {
			t.Errorf("device without the privilege: %v, want EPERM", err)
		}
		return
	}
	var st unix.Stat_t
	if err != nil || unix.Lstat(filepath.Join(root, "c"), &st) != nil || uint64(st.Rdev) != unix.Mkdev(1, 3) {
		t.Errorf("device: %v, rdev %x", err, st.Rdev)
	}
}

func mustStat(t *testing.T, p string) os.FileInfo {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

// group returns a group of the system, and whether there is one, that ok
// accepts.
func group(ok func(*user.Group) bool) (*user.Group, bool) {
	var gids []string
	if cur, err := user.Current(); err == nil {
		gids, _ = cur.GroupIds()
	}
	for g := 0; g < 1000; g++ {
		gids = append(gids, strconv.Itoa(g))
	}

	for _, gid := range gids {
		if grp, err := user.LookupGroupId(gid); err == nil && ok(grp) {
			return grp, true
		}
	}
	return nil, false
}

// A 9P2000 stat names a file's group by the group's name, not by the name
// of the user whose uid is the gid.
func TestStatGroupName(t *testing.T) {
	grp, ok := group(func(g *user.Group) bool {
		u, err := user.LookupId(g.Gid)
		return err != nil || u.Username != g.Name
	})
	if !ok {
		t.Skip("every group is named as the user with its number")
	}
	gid, _ := strconv.ParseUint(grp.Gid, 10, 32)

	_, root := testTree(t)
	if err := setMapped(node{path: filepath.Join(root, "file")}, mappedGid, 4, gid); err != nil {
		t.Skipf("setxattr: %v", err)
	}
	c, usr := connect(t, root)
	d, err := c.Stat(walkTo(t, c, attach(t, c, usr, ""), "file"))
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if d.Gid != grp.Name {
		t.Errorf("group %q, want %q", d.Gid, grp.Name)
	}
}

// A 9P2000 Twstat finds a group by its name, though no user has it.
func TestWstatGroupName(t *testing.T) {
	grp, ok := group(func(g *user.Group) bool {
		_, err := user.Lookup(g.Name)
		return err != nil
	})
	if !ok {
		t.Skip("every group is named as a user")
	}

	_, root := testTree(t)
	c, usr := connect(t, root)
	fid := walkTo(t, c, attach(t, c, usr, ""), "file")
	d := ninep.NewWstatDir()
	d.Gid = grp.Name
	if err := c.Wstat(fid, d); err != nil {
		t.Fatalf("Wstat group %q: %v", grp.Name, err)
	}
	if gid := hostXattr(t, filepath.Join(root, "file"), mappedGid); strconv.FormatUint(gid, 10) != grp.Gid {
		t.Errorf("gid %d, want %s", gid, grp.Gid)
	}
}

// Under passthrough a 9P2000.u Tcreate and Twstat set the setuid and
// setgid bits they ask for.
func TestPassthroughSetuid(t *testing.T) {
	_, root := testTree(t)
	c, usr := connectUfs(t, &Ufs{Root: root, Passthrough: true}, true)
	rootfid := attach(t, c, usr, "")

	create(t, c, rootfid, "suid", ninep.DMSETUID|0755, "")
	if m := hostMode(t, filepath.Join(root, "suid")); m != unix.S_IFREG|unix.S_ISUID|0755 {
		t.Errorf("create: host mode %o", m)
	}

	d := ninep.NewWstatDir()
	d.Mode = ninep.DMSETGID | 0750
	if err := c.Wstat(walkTo(t, c, rootfid, "file"), d); err != nil {
		t.Fatalf("Wstat: %v", err)
	}
	if m := hostMode(t, filepath.Join(root, "file")); m != unix.S_IFREG|unix.S_ISGID|0750 {
		t.Errorf("wstat: host mode %o", m)
	}
}

// noGroups is a user pool that knows no group.
type noGroups struct{ ninep.Users }

func (noGroups) Gid2Group(int) ninep.Group      { return nil }
func (noGroups) Gname2Group(string) ninep.Group { return nil }

// A 9P2000.u stat of a file whose group the user pool does not know names
// the group "none" and keeps its number.
func TestStatUnknownGroup(t *testing.T) {
	_, root := testTree(t)
	u := &Ufs{Root: root, Passthrough: true}
	u.Upool = noGroups{ninep.OsUsers}
	c, usr := connectUfs(t, u, true)

	d, err := c.Stat(walkTo(t, c, attach(t, c, usr, ""), "file"))
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if d.Gid != "none" || d.Gidnum != uint32(os.Getegid()) {
		t.Errorf("group %q %d, want \"none\" %d", d.Gid, d.Gidnum, os.Getegid())
	}
}
