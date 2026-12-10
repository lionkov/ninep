// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package srv

import (
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/lionkov/ninep"
)

const testTimeout = 5 * time.Second

// testOps hands every Tattach to the test without responding, and reports
// Flush calls without completing them, so that the test decides when a
// request in progress is flushed.
type testOps struct {
	attached chan *Req
	flushed  chan *Req
}

func newTestOps() *testOps {
	return &testOps{attached: make(chan *Req, 1), flushed: make(chan *Req, 2)}
}

func (o *testOps) Attach(req *Req) { o.attached <- req }
func (o *testOps) Flush(req *Req)  { o.flushed <- req }
func (*testOps) Walk(req *Req)     { req.RespondError(Eperm) }
func (*testOps) Open(req *Req)     { req.RespondError(Eperm) }
func (*testOps) Create(req *Req)   { req.RespondError(Eperm) }
func (*testOps) Read(req *Req)     { req.RespondError(Eperm) }
func (*testOps) Write(req *Req)    { req.RespondError(Eperm) }
func (*testOps) Clunk(req *Req)    { req.RespondError(Eperm) }
func (*testOps) Remove(req *Req)   { req.RespondError(Eperm) }
func (*testOps) Stat(req *Req)     { req.RespondError(Eperm) }
func (*testOps) Wstat(req *Req)    { req.RespondError(Eperm) }

// testClient speaks raw 9P2000 to a server over one end of a pipe.
type testClient struct {
	t    *testing.T
	conn net.Conn
	dotu bool // decode as 9P2000.u, or as 9P2000.L, does
}

// startTestServer starts a server with ops, connects to it, and completes
// the Tversion exchange.
func startTestServer(t *testing.T, ops interface{}) *testClient {
	c := connectTestClient(t, newTestServer(t, ops))
	c.version()
	return c
}

func newTestServer(t *testing.T, ops interface{}) *Srv {
	s := new(Srv)
	s.Id = "test"
	if !s.Start(ops) {
		t.Fatal("Start failed")
	}

	return s
}

// connectTestClient connects a new client to s, without a Tversion.
func connectTestClient(t *testing.T, s *Srv) *testClient {
	sconn, cconn := net.Pipe()
	t.Cleanup(func() { cconn.Close() })
	cconn.SetDeadline(time.Now().Add(testTimeout))
	s.NewConn(sconn)

	return &testClient{t: t, conn: cconn}
}

func (c *testClient) version() {
	c.negotiate("9P2000")
}

// negotiate sends a Tversion asking for ver and returns the version the
// server answered, which the client then decodes with.
func (c *testClient) negotiate(ver string) string {
	c.send(ninep.NOTAG, func(fc *ninep.Fcall) error {
		return ninep.PackTversion(fc, 8192, ver)
	})
	rc := c.recv()
	if rc.Type != ninep.Rversion {
		c.t.Fatalf("got %v, want Rversion", rc)
	}

	c.dotu = rc.Version == "9P2000.u" || rc.Version == "9P2000.L"
	return rc.Version
}

func (c *testClient) send(tag uint16, pack func(*ninep.Fcall) error) {
	fc := ninep.NewFcall(8192)
	if err := pack(fc); err != nil {
		c.t.Fatalf("pack: %v", err)
	}
	ninep.SetTag(fc, tag)
	if _, err := c.conn.Write(fc.Pkt); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

func (c *testClient) recv() *ninep.Fcall {
	buf := make([]byte, 8192)
	if _, err := io.ReadFull(c.conn, buf[:4]); err != nil {
		c.t.Fatalf("read size: %v", err)
	}
	sz, _ := ninep.Gint32(buf)
	if sz > uint32(len(buf)) {
		c.t.Fatalf("a message of %d bytes, longer than the msize of %d", sz, len(buf))
	}
	if _, err := io.ReadFull(c.conn, buf[4:sz]); err != nil {
		c.t.Fatalf("read message: %v", err)
	}
	fc, err, _ := ninep.Unpack(buf[:sz], c.dotu)
	if err != nil {
		c.t.Fatalf("unpack: %v", err)
	}

	return fc
}

func waitReq(t *testing.T, ch chan *Req, what string) *Req {
	select {
	case req := <-ch:
		return req
	case <-time.After(testTimeout):
		t.Fatalf("timed out waiting for %s", what)
		return nil
	}
}

// Each connection must send its own Tversion: one connection's does not
// admit requests on another.
func TestTversionPerConnection(t *testing.T) {
	s := newTestServer(t, newTestOps())
	connectTestClient(t, s).version()

	c := connectTestClient(t, s)
	c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTflush(fc, 2) })
	rc := c.recv()
	if want := errNoVersion.(*ninep.Error).Err; rc.Type != ninep.Rerror || rc.Error != want {
		t.Fatalf("got %v, want Rerror %q", rc, want)
	}

	c.version()
	c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTflush(fc, 2) })
	if rc := c.recv(); rc.Type != ninep.Rflush {
		t.Fatalf("after Tversion: got %v, want Rflush", rc)
	}
}

// Names with a slash or a NUL in them, and empty names, are refused before
// they reach the file server; so are "." and ".." as names to create.
func TestBadNames(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	ops := newTestOps()
	c := startTestServer(t, ops)
	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", ninep.NOUID, false)
	})
	waitReq(t, ops.attached, "Tattach").RespondRattach(&ninep.Qid{Type: ninep.QTDIR})
	if rc := c.recv(); rc.Type != ninep.Rattach {
		t.Fatalf("got %v, want Rattach", rc)
	}

	bad := Ebadname.(*ninep.Error).Err
	for _, names := range [][]string{{"a/b"}, {""}, {"a\x00"}, {"..", "/"}} {
		c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTwalk(fc, 1, 2, names) })
		if rc := c.recv(); rc.Type != ninep.Rerror || rc.Error != bad {
			t.Errorf("walk %q: got %v, want Rerror %q", names, rc, bad)
		}
	}

	for _, name := range []string{".", "..", "a/b", "", "a\x00"} {
		c.send(1, func(fc *ninep.Fcall) error {
			return ninep.PackTcreate(fc, 1, name, 0644, ninep.OREAD, "", false)
		})
		if rc := c.recv(); rc.Type != ninep.Rerror || rc.Error != bad {
			t.Errorf("create %q: got %v, want Rerror %q", name, rc, bad)
		}
	}

	// "." and ".." are names a walk may use: these reach the server's
	// Walk, which refuses everything.
	c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTwalk(fc, 1, 2, []string{".", ".."}) })
	if rc := c.recv(); rc.Type != ninep.Rerror || rc.Error != Eperm.(*ninep.Error).Err {
		t.Errorf("walk . ..: got %v, want the server's Rerror %q", rc, Eperm)
	}
}

// A walk that stops short, with newfid the same as fid, leaves fid where it
// was: neither the file it names nor its type changes.
func TestFsrvShortWalkLeavesFid(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	root := new(File)
	if err := root.Add(nil, "/", user, nil, ninep.DMDIR|0777, nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct {
		name string
		mode uint32
	}{{"sub", ninep.DMDIR | 0777}, {"file", 0666}} {
		if err := new(File).Add(root, f.name, user, nil, f.mode, nil); err != nil {
			t.Fatal(err)
		}
	}

	fs := NewFileSrv(root)
	if !fs.Start(fs) {
		t.Fatal("Start failed")
	}
	c := connectTestClient(t, &fs.Srv)
	c.version()
	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", ninep.NOUID, false)
	})
	if rc := c.recv(); rc.Type != ninep.Rattach {
		t.Fatalf("got %v, want Rattach", rc)
	}

	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTwalk(fc, 1, 1, []string{"file", "nonexistent"})
	})
	if rc := c.recv(); rc.Type != ninep.Rwalk || len(rc.Wqid) != 1 {
		t.Fatalf("walk file/nonexistent: got %v, want Rwalk with one qid", rc)
	}

	c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTwalk(fc, 1, 2, []string{"sub"}) })
	if rc := c.recv(); rc.Type != ninep.Rwalk || len(rc.Wqid) != 1 {
		t.Errorf("walk sub from fid 1 afterwards: got %v, want Rwalk with one qid", rc)
	}
}

// A read count near 4GiB, whose sum with the header overflows 32 bits, is
// too large for any msize: it must be refused, not reach the file server.
func TestReadCountOverflow(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	root := new(File)
	if err := root.Add(nil, "/", user, nil, ninep.DMDIR|0777, nil); err != nil {
		t.Fatal(err)
	}
	fs := NewFileSrv(root)
	if !fs.Start(fs) {
		t.Fatal("Start failed")
	}
	c := connectTestClient(t, &fs.Srv)
	c.version()
	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", ninep.NOUID, false)
	})
	c.recv()
	c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTopen(fc, 1, ninep.OREAD) })
	if rc := c.recv(); rc.Type != ninep.Ropen {
		t.Fatalf("got %v, want Ropen", rc)
	}

	for _, count := range []uint32{0xFFFFFFFF, 0xFFFFFFFC, 0xFFFFFFE8} {
		c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTread(fc, 1, 0, count) })
		if rc := c.recv(); rc.Type != ninep.Rerror || rc.Error != Etoolarge.(*ninep.Error).Err {
			t.Errorf("read of %#x bytes: got %v, want Rerror %q", count, rc, Etoolarge)
		}
	}
}

// A Tattach whose afid does not exist is refused, and the file server
// never sees it.
func TestAttachUnknownAfid(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	ops := newTestOps()
	c := startTestServer(t, ops)
	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, 7, user.Name(), "", ninep.NOUID, false)
	})
	if rc := c.recv(); rc.Type != ninep.Rerror || rc.Error != Eunknownfid.(*ninep.Error).Err {
		t.Fatalf("got %v, want Rerror %q", rc, Eunknownfid)
	}

	// The server's Attach would have run before the response was sent.
	select {
	case <-ops.attached:
		t.Errorf("the file server's Attach was called")
	default:
	}
}

// A request flushed before its turn to run is answered and never run.
func TestFlushedRequestNotRun(t *testing.T) {
	ops := newTestOps()
	s := newTestServer(t, ops)
	conn := &Conn{
		Srv:     s,
		Fidpool: make(map[uint32]*Fid),
		Reqs:    make(map[uint16]*Req),
		Reqout:  make(chan *Req, 1),
	}
	conn.versioned.Store(true)

	tc := ninep.NewFcall(8192)
	if err := ninep.PackTattach(tc, 1, ninep.NOFID, "nobody", "", ninep.NOUID, false); err != nil {
		t.Fatal(err)
	}
	ninep.SetTag(tc, 1)
	req := &Req{Tc: tc, Rc: ninep.NewFcall(8192), Conn: conn, status: reqFlush}
	conn.Reqs[1] = req
	req.process()

	select {
	case <-ops.attached:
		t.Errorf("the flushed Tattach reached the file server")
	default:
	}
	if len(conn.Reqout) != 0 {
		t.Errorf("a response was queued for the flushed request")
	}
}

// A Tclunk frees its fid even when the file server fails it.
func TestClunkFreesFidOnError(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	ops := newTestOps()
	c := startTestServer(t, ops)
	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", ninep.NOUID, false)
	})
	waitReq(t, ops.attached, "Tattach").RespondRattach(&ninep.Qid{Type: ninep.QTDIR})
	c.recv()

	// testOps fails every Clunk with Eperm.
	for _, want := range []error{Eperm, Eunknownfid} {
		c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTclunk(fc, 1) })
		if rc := c.recv(); rc.Type != ninep.Rerror || rc.Error != want.(*ninep.Error).Err {
			t.Fatalf("got %v, want Rerror %q", rc, want)
		}
	}
}

// A flushed Tclunk counts as never sent: its fid stays, even if its reply
// buffer, recycled, still holds an Rclunk.
func TestFlushedClunkKeepsFid(t *testing.T) {
	s := newTestServer(t, newTestOps())
	conn := &Conn{
		Srv:     s,
		Fidpool: make(map[uint32]*Fid),
		Reqs:    make(map[uint16]*Req),
		Reqout:  make(chan *Req, 1),
	}
	fid := conn.FidNew(1) // the pool's reference

	tc := ninep.NewFcall(8192)
	if err := ninep.PackTclunk(tc, 1); err != nil {
		t.Fatal(err)
	}
	ninep.SetTag(tc, 1)
	rc := ninep.NewFcall(8192)
	ninep.PackRclunk(rc)
	fid.IncRef() // the request's reference, as Process takes it
	req := &Req{Tc: tc, Rc: rc, Conn: conn, Fid: fid, status: reqWork}
	conn.Reqs[1] = req
	req.Flush()

	if conn.FidGet(1) == nil {
		t.Errorf("the flushed Tclunk freed its fid")
	}
}

// The errno of an error the os package returns reaches the client, not
// EIO.
func TestRespondErrorWrappedErrno(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	ops := newTestOps()
	s := newTestServer(t, ops)
	s.Dotu = true
	c := connectTestClient(t, s)
	if v := c.negotiate("9P2000.u"); v != "9P2000.u" {
		t.Fatalf("negotiated %q, want 9P2000.u", v)
	}

	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", ninep.NOUID, true)
	})
	err := &os.PathError{Op: "open", Path: "x", Err: syscall.ENOENT}
	waitReq(t, ops.attached, "Tattach").RespondError(err)
	if rc := c.recv(); rc.Type != ninep.Rerror || rc.Errornum != ninep.ENOENT || rc.Error != err.Error() {
		t.Fatalf("got %v, want Rerror %q with errno %d", rc, err.Error(), ninep.ENOENT)
	}
}

// openOps is testOps with an Open and a Read that succeed.
type openOps struct{ *testOps }

func (openOps) Open(req *Req) { req.RespondRopen(&ninep.Qid{}, 0) }
func (openOps) Read(req *Req) { req.RespondRread(nil) }

// A Topen refused because the fid is open leaves the fid open.
func TestRefusedOpenKeepsFidOpen(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	ops := openOps{newTestOps()}
	c := startTestServer(t, ops)
	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", ninep.NOUID, false)
	})
	waitReq(t, ops.attached, "Tattach").RespondRattach(&ninep.Qid{})
	c.recv()

	for _, want := range []uint8{ninep.Ropen, ninep.Rerror} {
		c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTopen(fc, 1, ninep.OREAD) })
		if rc := c.recv(); rc.Type != want {
			t.Fatalf("got %v, want type %d", rc, want)
		}
	}

	c.send(1, func(fc *ninep.Fcall) error { return ninep.PackTread(fc, 1, 0, 10) })
	if rc := c.recv(); rc.Type != ninep.Rread {
		t.Errorf("read after a refused second open: got %v, want Rread", rc)
	}
}

// The ename of an Rerror must be the error's text alone. The errno is a
// separate field; appending it to the text made clients report it twice.
func TestRerrorEname(t *testing.T) {
	c := startTestServer(t, newTestOps())
	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTclunk(fc, 42) // fid 42 was never attached
	})

	rc := c.recv()
	want := Eunknownfid.(*ninep.Error).Err
	if rc.Type != ninep.Rerror || rc.Error != want {
		t.Fatalf("got %v, want Rerror %q", rc, want)
	}
}

// Several Tflush messages for the same request must be answered in the
// order the server received them.
func TestFlushResponseOrder(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}

	ops := newTestOps()
	c := startTestServer(t, ops)
	c.send(1, func(fc *ninep.Fcall) error {
		return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", ninep.NOUID, false)
	})
	attach := waitReq(t, ops.attached, "Tattach")

	// Send the second Tflush only after the server has queued the first,
	// so that the order of arrival is certain.
	c.send(2, func(fc *ninep.Fcall) error { return ninep.PackTflush(fc, 1) })
	waitReq(t, ops.flushed, "first Flush call")
	c.send(3, func(fc *ninep.Fcall) error { return ninep.PackTflush(fc, 1) })
	waitReq(t, ops.flushed, "second Flush call")

	// Flush blocks until the responses are written, and the pipe is
	// unbuffered, so it must run while this goroutine reads them.
	go attach.Flush()

	for _, tag := range []uint16{2, 3} {
		if rc := c.recv(); rc.Type != ninep.Rflush || rc.Tag != tag {
			t.Fatalf("got %v, want Rflush with tag %d", rc, tag)
		}
	}
}
