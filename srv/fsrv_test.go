// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package srv

import (
	"os"
	"testing"

	"github.com/lionkov/ninep"
)

// startFsrv starts a file tree server whose root, a directory everyone
// may use, build fills, and attaches fid 1 to it as the current user.
func startFsrv(t *testing.T, build func(root *File, user ninep.User)) *testClient {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	root := new(File)
	if err := root.Add(nil, "/", user, nil, ninep.DMDIR|0777, nil); err != nil {
		t.Fatal(err)
	}
	build(root, user)

	fs := NewFileSrv(root)
	if !fs.Start(fs) {
		t.Fatal("Start failed")
	}
	c := connectTestClient(t, &fs.Srv)
	c.version()
	if rc := c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", ninep.NOUID, false)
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
