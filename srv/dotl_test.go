// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package srv

import (
	"bytes"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/lionkov/ninep"
)

// dotlOps is a file server for the 9P2000.L tests. Attach answers with a
// directory; Walk answers with a directory for each name that begins with
// "d" and a file for any other; Clunk succeeds and counts. Every other
// operation hands its request to the test on reqs, for the test to answer.
type dotlOps struct {
	reqs    chan *Req
	clunked atomic.Int32
}

func newDotlOps() *dotlOps { return &dotlOps{reqs: make(chan *Req, 1)} }

func (o *dotlOps) Attach(req *Req) { req.RespondRattach(&ninep.Qid{Type: ninep.QTDIR, Path: 1}) }

func (o *dotlOps) Walk(req *Req) {
	qids := make([]ninep.Qid, len(req.Tc.Wname))
	for i, name := range req.Tc.Wname {
		qids[i].Path = uint64(i + 2)
		if strings.HasPrefix(name, "d") {
			qids[i].Type = ninep.QTDIR
		}
	}
	req.RespondRwalk(qids)
}

func (o *dotlOps) Clunk(req *Req) {
	o.clunked.Add(1)
	req.RespondRclunk()
}

func (o *dotlOps) Open(req *Req)        { o.reqs <- req }
func (o *dotlOps) Create(req *Req)      { o.reqs <- req }
func (o *dotlOps) Read(req *Req)        { o.reqs <- req }
func (o *dotlOps) Write(req *Req)       { o.reqs <- req }
func (o *dotlOps) Remove(req *Req)      { o.reqs <- req }
func (o *dotlOps) Stat(req *Req)        { o.reqs <- req }
func (o *dotlOps) Wstat(req *Req)       { o.reqs <- req }
func (o *dotlOps) Statfs(req *Req)      { o.reqs <- req }
func (o *dotlOps) Lopen(req *Req)       { o.reqs <- req }
func (o *dotlOps) Lcreate(req *Req)     { o.reqs <- req }
func (o *dotlOps) Symlink(req *Req)     { o.reqs <- req }
func (o *dotlOps) Mknod(req *Req)       { o.reqs <- req }
func (o *dotlOps) Rename(req *Req)      { o.reqs <- req }
func (o *dotlOps) Readlink(req *Req)    { o.reqs <- req }
func (o *dotlOps) Getattr(req *Req)     { o.reqs <- req }
func (o *dotlOps) Setattr(req *Req)     { o.reqs <- req }
func (o *dotlOps) Xattrwalk(req *Req)   { o.reqs <- req }
func (o *dotlOps) Xattrcreate(req *Req) { o.reqs <- req }
func (o *dotlOps) Xattrcommit(req *Req) { o.reqs <- req }
func (o *dotlOps) Readdir(req *Req)     { o.reqs <- req }
func (o *dotlOps) Fsync(req *Req)       { o.reqs <- req }
func (o *dotlOps) Lock(req *Req)        { o.reqs <- req }
func (o *dotlOps) Getlock(req *Req)     { o.reqs <- req }
func (o *dotlOps) Link(req *Req)        { o.reqs <- req }
func (o *dotlOps) Mkdir(req *Req)       { o.reqs <- req }
func (o *dotlOps) Renameat(req *Req)    { o.reqs <- req }
func (o *dotlOps) Unlinkat(req *Req)    { o.reqs <- req }

// startDotl starts a 9P2000.L server, negotiates the dialect, and attaches
// fid 1 to its root directory.
func startDotl(t *testing.T) (*testClient, *dotlOps) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	ops := newDotlOps()
	s := new(Srv)
	s.Id = "test"
	s.Dotl = true
	if !s.Start(ops) {
		t.Fatal("Start failed")
	}

	c := connectTestClient(t, s)
	if v := c.negotiate("9P2000.L"); v != "9P2000.L" {
		t.Fatalf("negotiated %q, want 9P2000.L", v)
	}
	if rc := c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", uint32(user.Id()), true)
	}); rc.Type != ninep.Rattach {
		t.Fatalf("got %v, want Rattach", rc)
	}

	return c, ops
}

// rpc sends a request with tag 1 and returns the reply.
func (c *testClient) rpc(pack func(*ninep.Fcall) error) *ninep.Fcall {
	c.send(1, pack)
	return c.recv()
}

// served sends a request that must reach the file server, has the server
// answer it with answer, and returns the reply. answer may inspect the
// request first.
func (c *testClient) served(ops *dotlOps, pack func(*ninep.Fcall) error, answer func(*Req)) *ninep.Fcall {
	c.send(1, pack)
	answer(waitReq(c.t, ops.reqs, "the file server"))
	return c.recv()
}

// walk walks fid to newfid through names, which must succeed.
func (c *testClient) walk(fid, newfid uint32, names ...string) {
	if rc := c.rpc(func(fc *ninep.Fcall) error {
		return ninep.PackTwalk(fc, fid, newfid, names)
	}); rc.Type != ninep.Rwalk || len(rc.Wqid) != len(names) {
		c.t.Fatalf("walk %q: got %v", names, rc)
	}
}

// lopen opens fid with flags, which the file server grants.
func (c *testClient) lopen(ops *dotlOps, fid uint32, flags uint32) {
	if rc := c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTlopen(fc, fid, flags) },
		func(req *Req) { req.RespondRlopen(&ninep.Qid{}, 0) }); rc.Type != ninep.Rlopen {
		c.t.Fatalf("lopen fid %d: got %v", fid, rc)
	}
}

func wantRlerror(t *testing.T, what string, rc *ninep.Fcall, errno uint32) {
	t.Helper()
	if rc.Type != ninep.Rlerror || rc.Errornum != errno {
		t.Errorf("%s: got %v, want Rlerror %d", what, rc, errno)
	}
}

// noRequest checks that nothing reached the file server.
func noRequest(t *testing.T, ops *dotlOps, what string) {
	t.Helper()
	select {
	case req := <-ops.reqs:
		t.Errorf("%s reached the file server: %v", what, req.Tc)
	default:
	}
}

func TestDotlNegotiation(t *testing.T) {
	ops := newDotlOps()

	s := new(Srv)
	s.Dotl = true
	if !s.Start(ops) {
		t.Fatal("Start with a ReqOpsL server failed")
	}
	if v := connectTestClient(t, s).negotiate("9P2000.L"); v != "9P2000.L" {
		t.Errorf("Dotl server: negotiated %q, want 9P2000.L", v)
	}

	s = new(Srv)
	s.Dotu = true
	if !s.Start(ops) {
		t.Fatal("Start failed")
	}
	if v := connectTestClient(t, s).negotiate("9P2000.L"); v != "9P2000.u" {
		t.Errorf("server without Dotl: negotiated %q, want 9P2000.u", v)
	}

	s = new(Srv)
	if !s.Start(ops) {
		t.Fatal("Start failed")
	}
	if v := connectTestClient(t, s).negotiate("9P2000.L"); v != "9P2000" {
		t.Errorf("server without Dotl or Dotu: negotiated %q, want 9P2000", v)
	}

	s = new(Srv)
	s.Dotl = true
	if s.Start(newTestOps()) {
		t.Errorf("Start succeeded with Dotl and a server without ReqOpsL")
	}

	// A version the server does not understand gets "unknown", and no
	// session begins.
	s = new(Srv)
	if !s.Start(ops) {
		t.Fatal("Start failed")
	}
	c := connectTestClient(t, s)
	if v := c.negotiate("XYZ"); v != "unknown" {
		t.Errorf("version XYZ: negotiated %q, want unknown", v)
	}
	if rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTflush(fc, 2) }); rc.Type != ninep.Rerror {
		t.Errorf("after an unknown version: got %v, want Rerror", rc)
	}
}

func TestDotlRlerror(t *testing.T) {
	c, ops := startDotl(t)

	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 42) })
	wantRlerror(t, "clunk of an unknown fid", rc, ninep.EINVAL)

	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTgetattr(fc, 1, ninep.GABASIC) },
		func(req *Req) { req.RespondError(&os.PathError{Op: "stat", Path: "x", Err: syscall.ENOENT}) })
	wantRlerror(t, "getattr failing with a wrapped ENOENT", rc, ninep.ENOENT)

	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTgetattr(fc, 1, ninep.GABASIC) },
		func(req *Req) { req.RespondError(&ninep.Error{Err: "no errno"}) })
	wantRlerror(t, "getattr failing without an errno", rc, ninep.EIO)
}

// Each dialect has its own requests.
func TestDotlDialectGating(t *testing.T) {
	c, ops := startDotl(t)
	for _, pack := range []func(*ninep.Fcall) error{
		func(fc *ninep.Fcall) error { return ninep.PackTopen(fc, 1, ninep.OREAD) },
		func(fc *ninep.Fcall) error { return ninep.PackTcreate(fc, 1, "f", 0644, ninep.OREAD, "", true) },
		func(fc *ninep.Fcall) error { return ninep.PackTstat(fc, 1) },
		func(fc *ninep.Fcall) error { return ninep.PackTwstat(fc, 1, ninep.NewWstatDir(), true) },
	} {
		rc := c.rpc(pack)
		wantRlerror(t, "a 9P2000 request on a 9P2000.L connection", rc, ninep.ENOSYS)
	}
	noRequest(t, ops, "a 9P2000 request")

	c = startTestServer(t, ops)
	if rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTgetattr(fc, 1, ninep.GABASIC) }); rc.Type != ninep.Rerror || rc.Error != errUnknownType.(*ninep.Error).Err {
		t.Errorf("Tgetattr on a 9P2000 connection: got %v, want Rerror %q", rc, errUnknownType)
	}
}

// Dfid is looked up and checked like Fid, and handed to the file server.
func TestDotlDfid(t *testing.T) {
	c, ops := startDotl(t)
	c.walk(1, 2, "file")
	c.walk(1, 3, "dir")

	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTrename(fc, 2, 99, "new") })
	wantRlerror(t, "rename into an unknown fid", rc, ninep.EINVAL)

	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTrename(fc, 3, 2, "new") })
	wantRlerror(t, "rename into a file", rc, ninep.ENOTDIR)

	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTlink(fc, 3, 2, "a/b") })
	wantRlerror(t, "link with a slash in its name", rc, ninep.EINVAL)
	noRequest(t, ops, "a refused rename or link")

	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTrename(fc, 2, 3, "new") },
		func(req *Req) {
			if req.Fid == nil || req.Dfid == nil || req.Dfid.Type&ninep.QTDIR == 0 {
				t.Errorf("Rename got Fid %v, Dfid %v", req.Fid, req.Dfid)
			}
			req.RespondRrename()
		})
	if rc.Type != ninep.Rrename {
		t.Errorf("rename: got %v", rc)
	}

	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTrenameat(fc, 1, "old", 3, "new") },
		func(req *Req) {
			if req.Fid == nil || req.Dfid == nil || req.Tc.Oldname != "old" || req.Tc.Name != "new" {
				t.Errorf("Renameat got Fid %v, Dfid %v, %q to %q", req.Fid, req.Dfid, req.Tc.Oldname, req.Tc.Name)
			}
			req.RespondRrenameat()
		})
	if rc.Type != ninep.Rrenameat {
		t.Errorf("renameat: got %v", rc)
	}
}

func TestDotlLopenReaddir(t *testing.T) {
	c, ops := startDotl(t)
	c.walk(1, 2, "dir")

	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTreaddir(fc, 2, 0, 100) })
	wantRlerror(t, "readdir of an unopened directory", rc, ninep.EINVAL)

	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTlopen(fc, 2, ninep.LOWRONLY) })
	wantRlerror(t, "lopen of a directory for writing", rc, ninep.EISDIR)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTlopen(fc, 2, ninep.LONOACCESS) })
	wantRlerror(t, "lopen with no access mode", rc, ninep.EINVAL)
	noRequest(t, ops, "a refused lopen or readdir")

	c.lopen(ops, 2, ninep.LORDONLY|ninep.LODIRECTORY)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTlopen(fc, 2, ninep.LORDONLY) })
	wantRlerror(t, "lopen of an open fid", rc, ninep.EINVAL)

	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTreaddir(fc, 2, 0, 1<<20) })
	wantRlerror(t, "readdir larger than msize", rc, ninep.EINVAL)

	ent := ninep.Dirent{Qid: ninep.Qid{Path: 9}, Offset: 1, Type: ninep.DTREG, Name: "f"}
	buf := make([]byte, 64)
	n, _ := ninep.PackDirent(buf, &ent)
	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTreaddir(fc, 2, 0, 100) },
		func(req *Req) { req.RespondRreaddir(buf[:n]) })
	if rc.Type != ninep.Rreaddir || !bytes.Equal(rc.Data, buf[:n]) {
		t.Errorf("readdir: got %v", rc)
	}

	// Tlcreate turns the directory fid into the new file's, open.
	c.walk(1, 3, "dir")
	rc = c.served(ops, func(fc *ninep.Fcall) error {
		return ninep.PackTlcreate(fc, 3, "new", ninep.LORDWR|ninep.LOCREATE, 0644, 0)
	}, func(req *Req) { req.RespondRlcreate(&ninep.Qid{Path: 10}, 0) })
	if rc.Type != ninep.Rlcreate {
		t.Fatalf("lcreate: got %v", rc)
	}
	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTwrite(fc, 3, 0, 1, []byte("x")) },
		func(req *Req) { req.RespondRwrite(1) })
	if rc.Type != ninep.Rwrite {
		t.Errorf("write to the created file: got %v", rc)
	}
}

func TestDotlNames(t *testing.T) {
	c, ops := startDotl(t)
	c.walk(1, 2, "file")

	for _, name := range []string{".", "..", "a/b", ""} {
		rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTmkdir(fc, 1, name, 0755, 0) })
		wantRlerror(t, "mkdir "+name, rc, ninep.EINVAL)
		rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTunlinkat(fc, 1, name, 0) })
		wantRlerror(t, "unlinkat "+name, rc, ninep.EINVAL)
	}

	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTunlinkat(fc, 1, "x", 1) })
	wantRlerror(t, "unlinkat with unknown flags", rc, ninep.EINVAL)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTsymlink(fc, 2, "x", "y", 0) })
	wantRlerror(t, "symlink in a file", rc, ninep.ENOTDIR)
	noRequest(t, ops, "a request with a bad name")
}

func TestDotlXattrwalk(t *testing.T) {
	c, ops := startDotl(t)

	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTxattrwalk(fc, 1, 1, "user.x") })
	wantRlerror(t, "xattrwalk onto its own fid", rc, ninep.EINVAL)

	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTxattrwalk(fc, 1, 5, "user.x") },
		func(req *Req) {
			if req.Newfid == nil || req.Tc.Name != "user.x" {
				t.Errorf("Xattrwalk got Newfid %v, name %q", req.Newfid, req.Tc.Name)
			}
			req.RespondRxattrwalk([]byte("hello"))
		})
	if rc.Type != ninep.Rxattrwalk || rc.AttrSize != 5 {
		t.Fatalf("xattrwalk: got %v, want Rxattrwalk of 5 bytes", rc)
	}

	for _, r := range []struct {
		offset uint64
		count  uint32
		want   string
	}{{0, 100, "hello"}, {3, 1, "l"}, {5, 10, ""}, {1 << 40, 10, ""}} {
		rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTread(fc, 5, r.offset, r.count) })
		if rc.Type != ninep.Rread || string(rc.Data) != r.want {
			t.Errorf("read %d at %d: got %v, want %q", r.count, r.offset, rc, r.want)
		}
	}

	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTwrite(fc, 5, 0, 1, []byte("x")) })
	wantRlerror(t, "write to an xattrwalk fid", rc, ninep.EINVAL)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTgetattr(fc, 5, ninep.GABASIC) })
	wantRlerror(t, "getattr of an attribute fid", rc, ninep.EINVAL)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTwalk(fc, 5, 6, nil) })
	wantRlerror(t, "walk from an attribute fid", rc, ninep.EINVAL)
	noRequest(t, ops, "a request on an attribute fid")

	clunked := ops.clunked.Load()
	if rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 5) }); rc.Type != ninep.Rclunk {
		t.Errorf("clunk: got %v", rc)
	}
	if ops.clunked.Load() != clunked {
		t.Errorf("the clunk of an xattrwalk fid reached the file server's Clunk")
	}
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 5) })
	wantRlerror(t, "second clunk", rc, ninep.EINVAL)

	// An attribute fid names no file to remove; the Tremove fails, and
	// frees the fid as a failed Tremove does.
	c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTxattrwalk(fc, 1, 6, "") },
		func(req *Req) { req.RespondRxattrwalk([]byte("user.x\x00")) })
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTremove(fc, 6) })
	wantRlerror(t, "remove of an attribute fid", rc, ninep.EINVAL)
	noRequest(t, ops, "the remove of an attribute fid")
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 6) })
	wantRlerror(t, "clunk after the remove", rc, ninep.EINVAL)
}

func TestDotlXattrcreate(t *testing.T) {
	c, ops := startDotl(t)

	// xattrcreate makes fid an attribute fid for writing, wants an
	// unopened fid, and returns it to the file server at the clunk.
	create := func(fid uint32, name string, size uint64) {
		t.Helper()
		c.walk(1, fid, "file")
		if rc := c.served(ops, func(fc *ninep.Fcall) error {
			return ninep.PackTxattrcreate(fc, fid, name, size, ninep.XATTRCREATE)
		}, func(req *Req) { req.RespondRxattrcreate() }); rc.Type != ninep.Rxattrcreate {
			t.Fatalf("xattrcreate: got %v", rc)
		}
	}

	c.walk(1, 2, "file")
	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTxattrcreate(fc, 2, "user.x", xattrSizeMax+1, 0) })
	wantRlerror(t, "xattrcreate over 64KiB", rc, ninep.E2BIG)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTxattrcreate(fc, 2, "user.x", 1, 4) })
	wantRlerror(t, "xattrcreate with unknown flags", rc, ninep.EINVAL)
	noRequest(t, ops, "a refused xattrcreate")

	create(3, "user.x", 5)
	for _, w := range []struct {
		offset uint64
		data   string
	}{{0, "hel"}, {3, "lo"}} {
		if rc := c.rpc(func(fc *ninep.Fcall) error {
			return ninep.PackTwrite(fc, 3, w.offset, uint32(len(w.data)), []byte(w.data))
		}); rc.Type != ninep.Rwrite || int(rc.Count) != len(w.data) {
			t.Errorf("write %q at %d: got %v", w.data, w.offset, rc)
		}
	}
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTwrite(fc, 3, 4, 2, []byte("xx")) })
	wantRlerror(t, "write past the declared size", rc, ninep.EINVAL)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTwrite(fc, 3, 1<<63, 1, []byte("x")) })
	wantRlerror(t, "write at a huge offset", rc, ninep.EINVAL)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTread(fc, 3, 0, 5) })
	wantRlerror(t, "read of an xattrcreate fid", rc, ninep.EINVAL)

	// The commit fails; the fid is gone all the same.
	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 3) },
		func(req *Req) {
			name, flags, value, ok := req.Fid.Xattr()
			if !ok || name != "user.x" || flags != ninep.XATTRCREATE || string(value) != "hello" {
				t.Errorf("Xattrcommit got %q %d %q %v", name, flags, value, ok)
			}
			req.RespondError(&os.PathError{Op: "setxattr", Path: "f", Err: syscall.EACCES})
		})
	wantRlerror(t, "failed commit", rc, ninep.EACCES)
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 3) })
	wantRlerror(t, "clunk after a failed commit", rc, ninep.EINVAL)

	// A value left short is refused at the clunk without reaching the
	// file server, and the fid is gone.
	create(4, "user.y", 5)
	c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTwrite(fc, 4, 0, 2, []byte("he")) })
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 4) })
	wantRlerror(t, "clunk of a short value", rc, ninep.EINVAL)
	noRequest(t, ops, "the commit of a short value")
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 4) })
	wantRlerror(t, "clunk after a short value", rc, ninep.EINVAL)

	// An empty value asks for removal; the commit succeeds.
	create(5, "user.z", 0)
	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 5) },
		func(req *Req) {
			if _, _, value, ok := req.Fid.Xattr(); !ok || len(value) != 0 {
				t.Errorf("Xattrcommit of an empty value got %q %v", value, ok)
			}
			req.RespondRclunk()
		})
	if rc.Type != ninep.Rclunk {
		t.Errorf("commit of an empty value: got %v", rc)
	}
}

func TestDotlLock(t *testing.T) {
	c, ops := startDotl(t)
	c.walk(1, 2, "file")
	lock := ninep.Lock{Type: ninep.LTWRLCK, Start: 0, Length: 10, ProcID: 1, ClientID: "c"}

	rc := c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTlock(fc, 2, &lock) })
	wantRlerror(t, "lock of an unopened file", rc, ninep.EINVAL)

	c.lopen(ops, 2, ninep.LORDWR)
	bad := lock
	bad.Type = 7
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTlock(fc, 2, &bad) })
	wantRlerror(t, "lock of an unknown type", rc, ninep.EINVAL)
	bad.Type = ninep.LTUNLCK
	rc = c.rpc(func(fc *ninep.Fcall) error { return ninep.PackTgetlock(fc, 2, &bad) })
	wantRlerror(t, "getlock of an unlock", rc, ninep.EINVAL)
	noRequest(t, ops, "a refused lock")

	rc = c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTlock(fc, 2, &lock) },
		func(req *Req) { req.RespondRlock(ninep.LSBLOCKED) })
	if rc.Type != ninep.Rlock || rc.LockStatus != ninep.LSBLOCKED {
		t.Errorf("lock: got %v", rc)
	}
}
