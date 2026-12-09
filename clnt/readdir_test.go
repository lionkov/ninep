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
	"testing"

	"github.com/lionkov/ninep"
	"github.com/lionkov/ninep/srv/ufs"
)

// mountUfs starts a ufs server exporting root and mounts it as the
// current user, speaking 9P2000.u.
func mountUfs(t *testing.T, root string) *Clnt {
	return mountVersion(t, &ufs.Ufs{Root: root}, "9P2000.u")
}

// mountVersion starts u, which speaks 9P2000.u and whatever else its
// fields say, and mounts it as the current user asking for the dialect
// version.
func mountVersion(t *testing.T, u *ufs.Ufs, version string) *Clnt {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	u.Id = "ufs"
	u.Dotu = true
	u.Msize = 8192 + ninep.IOHDRSZ
	if !u.Start(u) {
		t.Fatal("Start failed")
	}

	sconn, cconn := net.Pipe()
	u.NewConn(sconn)
	c, err := MountConnVersion(cconn, "", 8192, user, version)
	if err != nil {
		t.Fatalf("MountConnVersion: %v", err)
	}
	t.Cleanup(c.Unmount)
	return c
}

// Readdir(n) returns n entries at a time, and loses none.
func TestReaddirCount(t *testing.T) {
	root := t.TempDir()
	const files = 200
	for i := 0; i < files; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprint(i)), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	c := mountUfs(t, root)

	dir, err := c.FOpen("/", ninep.OREAD)
	if err != nil {
		t.Fatalf("FOpen: %v", err)
	}
	seen := map[string]bool{}
	for {
		d, err := dir.Readdir(7)
		if err != nil && err != io.EOF {
			t.Fatalf("Readdir: %v", err)
		}
		if len(d) > 7 {
			t.Fatalf("Readdir(7) returned %d entries", len(d))
		}
		for _, e := range d {
			if seen[e.Name] {
				t.Errorf("%q returned twice", e.Name)
			}
			seen[e.Name] = true
		}
		if err == io.EOF || len(d) == 0 {
			break
		}
	}
	if len(seen) != files {
		t.Errorf("Readdir returned %d of %d files", len(seen), files)
	}
}
