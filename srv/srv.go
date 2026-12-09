// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// The srv package provides definitions and functions used to implement
// a 9P2000 file server.
package srv

import (
	"github.com/lionkov/ninep"
	"net"
	"sync"
	"sync/atomic"
)

type reqStatus int

const (
	reqFlush     reqStatus = (1 << iota) /* request is flushed (no response will be sent) */
	reqWork                              /* goroutine is currently working on it */
	reqResponded                         /* response is already produced */
	reqSaved                             /* no response was produced after the request is worked on */
)

// Debug flags
const (
	DbgPrintFcalls  = (1 << iota) // print all 9P messages on stderr
	DbgPrintPackets               // print the raw packets on stderr
	DbgLogFcalls                  // keep the last N 9P messages (can be accessed over http)
	DbgLogPackets                 // keep the last N 9P messages (can be accessed over http)
)

var Eunknownfid error = &ninep.Error{"unknown fid", ninep.EINVAL}
var Enoauth error = &ninep.Error{"no authentication required", ninep.EINVAL}
var Einuse error = &ninep.Error{"fid already in use", ninep.EINVAL}
var Ebaduse error = &ninep.Error{"bad use of fid", ninep.EINVAL}
var Eopen error = &ninep.Error{"fid already opened", ninep.EINVAL}
var Enotdir error = &ninep.Error{"not a directory", ninep.ENOTDIR}
var Eperm error = &ninep.Error{"permission denied", ninep.EPERM}
var Etoolarge error = &ninep.Error{"i/o count too large", ninep.EINVAL}
var Ebadoffset error = &ninep.Error{"bad offset in directory read", ninep.EINVAL}
var Edirchange error = &ninep.Error{"cannot convert between files and directories", ninep.EINVAL}
var Enouser error = &ninep.Error{"unknown user", ninep.EINVAL}
var Enotimpl error = &ninep.Error{"not implemented", ninep.EINVAL}
var errNoVersion error = &ninep.Error{Err: "Non-Tversion message received before Tversion sent", Errornum: ninep.EINVAL}
var Ebadname error = &ninep.Error{Err: "invalid file name", Errornum: ninep.EINVAL}
var Eisdir error = &ninep.Error{Err: "is a directory", Errornum: ninep.EISDIR}
var errUnknownType error = &ninep.Error{Err: "unknown message type", Errornum: ninep.EINVAL}
var errNotDotl error = &ninep.Error{Err: "not a 9P2000.L request", Errornum: ninep.ENOSYS}

// Authentication operations. The file server should implement them if
// it requires user authentication. The authentication in 9P2000 is
// done by creating special authentication fids and performing I/O
// operations on them. Once the authentication is done, the authentication
// fid can be used by the user to get access to the actual files.
type AuthOps interface {
	// AuthInit is called when the user starts the authentication
	// process on Fid afid. The user that is being authenticated
	// is referred by afid.User. The function should return the Qid
	// for the authentication file, or an Error if the user can't be
	// authenticated
	AuthInit(afid *Fid, aname string) (*ninep.Qid, error)

	// AuthDestroy is called when an authentication fid is destroyed.
	AuthDestroy(afid *Fid)

	// AuthCheck is called after the authentication process is finished
	// when the user tries to attach to the file server. If the function
	// returns nil, the authentication was successful and the user has
	// permission to access the files.
	AuthCheck(fid *Fid, afid *Fid, aname string) error

	// AuthRead is called when the user attempts to read data from an
	// authentication fid.
	AuthRead(afid *Fid, offset uint64, data []byte) (count int, err error)

	// AuthWrite is called when the user attempts to write data to an
	// authentication fid.
	AuthWrite(afid *Fid, offset uint64, data []byte) (count int, err error)
}

// Connection operations. These should be implemented if the file server
// needs to be called when a connection is opened or closed.
type ConnOps interface {
	ConnOpened(*Conn)
	ConnClosed(*Conn)
}

// Fid operations. This interface should be implemented if the file server
// needs to be called when a Fid is destroyed.
type FidOps interface {
	FidDestroy(*Fid)
}

// Request operations. This interface should be implemented if the file server
// needs to bypass the default request process, or needs to perform certain
// operations before the (any) request is processed, or before (any) response
// sent back to the client.
type ReqProcessOps interface {
	// Called when a new request is received from the client. If the
	// interface is not implemented, (req *Req) srv.Process() method is
	// called. If the interface is implemented, it is the user's
	// responsibility to call srv.Process. If srv.Process isn't called,
	// Fid, Afid and Newfid fields in Req are not set, and the ReqOps
	// methods are not called.
	ReqProcess(*Req)

	// Called when a request is responded, i.e. when (req *Req)srv.Respond()
	// is called and before the response is sent. If the interface is not
	// implemented, (req *Req) srv.PostProcess() method is called to finalize
	// the request. If the interface is implemented and ReqProcess calls
	// the srv.Process method, ReqRespond should call the srv.PostProcess
	// method.
	ReqRespond(*Req)
}

// Flush operation. This interface should be implemented if the file server
// can flush pending requests. If the interface is not implemented, requests
// that were passed to the file server implementation won't be flushed.
// The flush method should call the (req *Req) srv.Flush() method if the flush
// was successful so the request can be marked appropriately.
type FlushOp interface {
	Flush(*Req)
}

// Request operations. This interface should be implemented by all file servers.
// The operations correspond directly to most of the 9P2000 message types.
type ReqOps interface {
	Attach(*Req)
	Walk(*Req)
	Open(*Req)
	Create(*Req)
	Read(*Req)
	Write(*Req)
	Clunk(*Req)
	Remove(*Req)
	Stat(*Req)
	Wstat(*Req)
}

// Request operations for 9P2000.L. A file server that sets Srv.Dotl must
// implement them as well as ReqOps; Start fails otherwise. A 9P2000.L
// connection uses ReqOps for Attach, Walk, Read, Write, Clunk and Remove,
// and never Open, Create, Stat or Wstat.
//
// srv checks what it can before an operation sees a request: its fids
// exist; Fid, and Dfid, are directories where the request needs one;
// names are single entries; a fid is open, or not, as the request needs;
// counts fit the connection's msize. A fid made by Txattrwalk or
// Txattrcreate reaches none of these operations but Xattrcommit.
type ReqOpsL interface {
	Statfs(*Req)
	Lopen(*Req)   // Tc.Flags holds the LO* flags
	Lcreate(*Req) // create Tc.Name in the directory Fid, which becomes the new file's fid
	Symlink(*Req)
	Mknod(*Req)
	Rename(*Req) // Fid to Tc.Name in the directory Dfid
	Readlink(*Req)
	Getattr(*Req)
	Setattr(*Req)

	// Xattrwalk responds with RespondRxattrwalk and the value of the
	// attribute Tc.Name of Fid, or, if the name is empty, Fid's attribute
	// names, each followed by a NUL. srv keeps the value with Newfid and
	// serves the reads of it.
	Xattrwalk(*Req)

	// Xattrcreate accepts the attribute Tc.Name of Tc.AttrSize bytes
	// with Tc.Flags (XATTR*) for Fid, with RespondRxattrcreate, or
	// refuses it. srv collects the value the client writes.
	Xattrcreate(*Req)

	// Xattrcommit sets the attribute a Txattrcreate made Fid for, once
	// its value is complete, and responds with RespondRclunk; the request
	// is the fid's Tclunk. Fid.Xattr returns the name, flags and value;
	// an empty value asks for the attribute's removal. The fid is freed
	// whatever the outcome.
	Xattrcommit(*Req)

	Readdir(*Req)
	Fsync(*Req)
	Lock(*Req)
	Getlock(*Req)
	Link(*Req) // Tc.Name in the directory Dfid, a link to Fid
	Mkdir(*Req)
	Renameat(*Req) // Tc.Oldname in the directory Fid to Tc.Name in the directory Dfid
	Unlinkat(*Req)
}

type StatsOps interface {
	statsRegister()
	statsUnregister()
}

// The Srv type contains the basic fields used to control the 9P2000
// file server. Each file server implementation should create a value
// of Srv type, initialize the values it cares about and pass the
// struct to the (Srv *) srv.Start(ops) method together with the object
// that implements the file server operations.
type Srv struct {
	sync.Mutex
	Id         string      // Used for debugging and stats
	Msize      uint32      // Maximum size of the 9P2000 messages supported by the server
	Dotu       bool        // If true, the server supports the 9P2000.u extension
	Dotl       bool        // If true, the server supports 9P2000.L; its ops must implement ReqOpsL
	Debuglevel int         // debug level
	Upool      ninep.Users // Interface for finding users and groups known to the file server
	Maxpend    int         // Maximum pending outgoing requests
	Log        *ninep.Logger
	Versioned  uint32 // How many times a connection has negotiated a version (statistics only)

	ops   interface{}     // operations
	conns map[*Conn]*Conn // List of connections
}

// The Conn type represents a connection from a client to the file server
type Conn struct {
	sync.Mutex
	Srv        *Srv
	Msize      uint32 // maximum size of 9P2000 messages for the connection
	Dotu       bool   // if true, both the client and the server speak 9P2000.u
	Dotl       bool   // if true, both the client and the server speak 9P2000.L
	Id         string // used for debugging and stats
	Debuglevel int

	// Set by the connection's first Tversion; until then every other
	// request is refused.
	versioned atomic.Bool

	conn    net.Conn
	Fidpool map[uint32]*Fid
	Reqs    map[uint16]*Req // all outstanding requests

	Reqout chan *Req
	rchan  chan *ninep.Fcall
	done   chan bool

	// stats
	nreqs   int    // number of requests processed by the server
	tsz     uint64 // total size of the T messages received
	rsz     uint64 // total size of the R messages sent
	npend   int    // number of currently pending messages
	maxpend int    // maximum number of pending messages
	nreads  int    // number of reads
	nwrites int    // number of writes
}

// The Fid type identifies a file on the file server.
// A new Fid is created when the user attaches to the file server (the Attach
// operation), or when Walk-ing to a file. The Fid values are created
// automatically by the srv implementation. The FidDestroy operation is called
// when a Fid is destroyed.
type Fid struct {
	sync.Mutex
	fid       uint32
	refcount  int
	opened    bool        // True if the Fid is opened
	Fconn     *Conn       // Connection the Fid belongs to
	Omode     uint8       // Open mode (ninep.O* flags), if the fid is opened
	Type      uint8       // Fid type (ninep.QT* flags)
	Diroffset uint64      // If directory, the next valid read position
	User      ninep.User  // The Fid's user
	Aux       interface{} // Can be used by the file server implementation for per-Fid data

	// Set for a fid made by Txattrwalk or Txattrcreate (9P2000.L); srv
	// serves its reads and writes. Guarded by the Fid's lock.
	xattr *xattr
}

// The extended attribute a fid stands for.
type xattr struct {
	create  bool   // made by Txattrcreate: written, and set at its clunk
	name    string // Txattrcreate's
	flags   uint32 // Txattrcreate's
	value   []byte // the value read, or the buffer the writes fill
	written int    // how far the writes have reached in value
}

// Xattr returns the name, XATTR* flags and value of the extended attribute
// a Txattrcreate made fid for, as Xattrcommit is to set it. An empty value
// asks for the attribute's removal. ok is false for any other fid.
func (fid *Fid) Xattr() (name string, flags uint32, value []byte, ok bool) {
	fid.Lock()
	defer fid.Unlock()
	if fid.xattr == nil || !fid.xattr.create {
		return "", 0, nil, false
	}

	return fid.xattr.name, fid.xattr.flags, fid.xattr.value, true
}

// The Req type represents a 9P2000 request. Each request has a
// T-message (Tc) and a R-message (Rc). If the ReqProcessOps don't
// override the default behavior, the implementation initializes Fid,
// Afid and Newfid values and automatically keeps track on when the Fids
// should be destroyed.
type Req struct {
	sync.Mutex
	Tc     *ninep.Fcall // Incoming 9P2000 message
	Rc     *ninep.Fcall // Outgoing 9P2000 response
	Fid    *Fid         // The Fid value for all messages that contain fid[4]
	Afid   *Fid         // The Fid value for the messages that contain afid[4] (Tauth and Tattach)
	Newfid *Fid         // The Fid value for the messages that contain newfid[4] (Twalk, Txattrwalk)
	Dfid   *Fid         // The directory that receives a new name (Trename, Tlink, Trenameat)
	Conn   *Conn        // Connection that the request belongs to

	xattrValue []byte // what Xattrwalk responded with, until Newfid takes it

	status     reqStatus
	flushreq   *Req
	prev, next *Req
}

// The Start method should be called once the file server implementor
// initializes the Srv struct with the preferred values. It sets default
// values to the fields that are not initialized and creates the goroutines
// required for the server's operation. The method receives an empty
// interface value, ops, that should implement the interfaces the file server is
// interested in. Ops must implement the ReqOps interface.
func (srv *Srv) Start(ops interface{}) bool {
	if _, ok := (ops).(ReqOps); !ok {
		return false
	}

	if _, ok := (ops).(ReqOpsL); srv.Dotl && !ok {
		return false
	}

	srv.ops = ops
	if srv.Upool == nil {
		srv.Upool = ninep.OsUsers
	}

	if srv.Msize < ninep.IOHDRSZ {
		srv.Msize = ninep.MSIZE
	}

	if srv.Log == nil {
		srv.Log = ninep.NewLogger(1024)
	}

	if sop, ok := (interface{}(srv)).(StatsOps); ok {
		sop.statsRegister()
	}

	return true
}

func (srv *Srv) String() string {
	return srv.Id
}

func (req *Req) process() {
	req.Lock()
	flushed := (req.status & reqFlush) != 0
	if !flushed {
		req.status |= reqWork
	}
	req.Unlock()

	// A request flushed before it started is answered, by the Rflush,
	// and never run.
	if flushed {
		req.Respond()
		return
	}

	if rop, ok := (req.Conn.Srv.ops).(ReqProcessOps); ok {
		rop.ReqProcess(req)
	} else {
		req.Process()
	}

	req.Lock()
	req.status &= ^reqWork
	if !(req.status&reqResponded != 0) {
		req.status |= reqSaved
	}
	req.Unlock()
}

// Performs the default processing of a request. Initializes
// the Fid, Afid and Newfid fields and calls the appropriate
// ReqOps operation for the message. The file server implementer
// should call it only if the file server implements the ReqProcessOps
// within the ReqProcess operation.
func (req *Req) Process() {
	conn := req.Conn
	srv := conn.Srv
	tc := req.Tc

	if tc.Type != ninep.Tversion && !conn.versioned.Load() {
		req.RespondError(errNoVersion)
		return
	}

	// 9P2000.L's requests have the types below 100. A 9P2000.L
	// connection uses Tlopen, Tlcreate, Tgetattr and Tsetattr where the
	// older dialects use these four.
	if tc.Type < ninep.Tversion && !conn.Dotl {
		req.RespondError(errUnknownType)
		return
	}
	if conn.Dotl {
		switch tc.Type {
		case ninep.Topen, ninep.Tcreate, ninep.Tstat, ninep.Twstat:
			req.RespondError(errNotDotl)
			return
		}
	}

	if tc.Fid != ninep.NOFID && tc.Type != ninep.Tattach {
		srv.Lock()
		req.Fid = conn.FidGet(tc.Fid)
		srv.Unlock()
		if req.Fid == nil {
			req.RespondError(Eunknownfid)
			return
		}
	}

	if tc.Dfid != ninep.NOFID {
		if req.Dfid = conn.FidGet(tc.Dfid); req.Dfid == nil {
			req.RespondError(Eunknownfid)
			return
		}
	}

	switch tc.Type {
	default:
		req.RespondError(errUnknownType)

	case ninep.Tversion:
		srv.version(req)

	case ninep.Tauth:
		srv.auth(req)

	case ninep.Tattach:
		srv.attach(req)

	case ninep.Tflush:
		srv.flush(req)

	case ninep.Twalk:
		srv.walk(req)

	case ninep.Topen:
		srv.open(req)

	case ninep.Tcreate:
		srv.create(req)

	case ninep.Tread:
		srv.read(req)

	case ninep.Twrite:
		srv.write(req)

	case ninep.Tclunk:
		srv.clunk(req)

	case ninep.Tremove:
		srv.remove(req)

	case ninep.Tstat:
		srv.stat(req)

	case ninep.Twstat:
		srv.wstat(req)

	case ninep.Tstatfs:
		srv.statfs(req)

	case ninep.Tlopen:
		srv.lopen(req)

	case ninep.Tlcreate:
		srv.lcreate(req)

	case ninep.Tsymlink:
		srv.symlink(req)

	case ninep.Tmknod:
		srv.mknod(req)

	case ninep.Trename:
		srv.rename(req)

	case ninep.Treadlink:
		srv.readlink(req)

	case ninep.Tgetattr:
		srv.getattr(req)

	case ninep.Tsetattr:
		srv.setattr(req)

	case ninep.Txattrwalk:
		srv.xattrwalk(req)

	case ninep.Txattrcreate:
		srv.xattrcreate(req)

	case ninep.Treaddir:
		srv.readdir(req)

	case ninep.Tfsync:
		srv.fsync(req)

	case ninep.Tlock:
		srv.lock(req)

	case ninep.Tgetlock:
		srv.getlock(req)

	case ninep.Tlink:
		srv.link(req)

	case ninep.Tmkdir:
		srv.mkdir(req)

	case ninep.Trenameat:
		srv.renameat(req)

	case ninep.Tunlinkat:
		srv.unlinkat(req)
	}
}

// Performs the post processing required if the (*Req) Process() method
// is called for a request. The file server implementer should call it
// only if the file server implements the ReqProcessOps within the
// ReqRespond operation.
func (req *Req) PostProcess() {
	srv := req.Conn.Srv

	/* call the post-handlers (if needed) */
	switch req.Tc.Type {
	case ninep.Tauth:
		srv.authPost(req)

	case ninep.Tattach:
		srv.attachPost(req)

	case ninep.Twalk:
		srv.walkPost(req)

	case ninep.Topen:
		srv.openPost(req)

	case ninep.Tcreate:
		srv.createPost(req)

	case ninep.Tread:
		srv.readPost(req)

	case ninep.Tclunk:
		srv.clunkPost(req)

	case ninep.Tremove:
		srv.removePost(req)

	case ninep.Tlopen:
		srv.lopenPost(req)

	case ninep.Tlcreate:
		srv.lcreatePost(req)

	case ninep.Txattrwalk:
		srv.xattrwalkPost(req)

	case ninep.Txattrcreate:
		srv.xattrcreatePost(req)
	}

	if req.Fid != nil {
		req.Fid.DecRef()
		req.Fid = nil
	}

	if req.Dfid != nil {
		req.Dfid.DecRef()
		req.Dfid = nil
	}

	if req.Afid != nil {
		req.Afid.DecRef()
		req.Afid = nil
	}

	if req.Newfid != nil {
		req.Newfid.DecRef()
		req.Newfid = nil
	}
}

// The Respond method sends response back to the client. The req.Rc value
// should be initialized and contain valid 9P2000 message. In most cases
// the file server implementer shouldn't call this method directly. Instead
// one of the RespondR* methods should be used.
func (req *Req) Respond() {
	var flushreqs *Req

	conn := req.Conn
	req.Lock()
	status := req.status
	req.status |= reqResponded
	req.status &= ^reqWork
	req.Unlock()

	if (status & reqResponded) != 0 {
		return
	}

	/* remove the request and all requests flushing it */
	conn.Lock()
	nextreq := req.prev
	if nextreq != nil {
		nextreq.next = nil
		// if there are flush requests, move them to the next request
		if req.flushreq != nil {
			var p *Req = nil
			r := nextreq.flushreq
			for ; r != nil; p, r = r, r.flushreq {
			}

			if p == nil {
				nextreq.flushreq = req.flushreq
			} else {
				p.next = req.flushreq
			}
		}

		flushreqs = nil
	} else {
		delete(conn.Reqs, req.Tc.Tag)
		flushreqs = req.flushreq
	}
	conn.Unlock()

	if rop, ok := (req.Conn.Srv.ops).(ReqProcessOps); ok {
		rop.ReqRespond(req)
	} else {
		req.PostProcess()
	}

	if (status & reqFlush) == 0 {
		conn.Reqout <- req
	}

	// process the next request with the same tag (if available)
	if nextreq != nil {
		go nextreq.process()
	}

	// respond to the flush messages
	// can't send the responses directly to conn.reqout, because the
	// the flushes may be in a tag group too
	for freq := flushreqs; freq != nil; freq = freq.flushreq {
		freq.Respond()
	}
}

// flushed reports whether the request was flushed: its response, if
// any, is never sent.
func (req *Req) flushed() bool {
	req.Lock()
	defer req.Unlock()
	return req.status&reqFlush != 0
}

// Should be called to cancel a request. Should only be called
// from the Flush operation if the FlushOp is implemented.
func (req *Req) Flush() {
	req.Lock()
	req.status |= reqFlush
	req.Unlock()
	req.Respond()
}

// Lookup a Fid struct based on the 32-bit identifier sent over the wire.
// Returns nil if the fid is not found. Increases the reference count of
// the returned fid. The user is responsible to call DecRef once it no
// longer needs it.
func (conn *Conn) FidGet(fidno uint32) *Fid {
	conn.Lock()
	fid, present := conn.Fidpool[fidno]
	conn.Unlock()
	if present {
		fid.IncRef()
	}

	return fid
}

// Creates a new Fid struct for the fidno integer. Returns nil
// if the Fid for that number already exists. The returned fid
// has reference count set to 1.
func (conn *Conn) FidNew(fidno uint32) *Fid {
	conn.Lock()
	_, present := conn.Fidpool[fidno]
	if present {
		conn.Unlock()
		return nil
	}

	fid := new(Fid)
	fid.fid = fidno
	fid.refcount = 1
	fid.Fconn = conn
	conn.Fidpool[fidno] = fid
	conn.Unlock()

	return fid
}

func (conn *Conn) String() string {
	return conn.Srv.Id + "/" + conn.Id
}

// Increase the reference count for the fid.
func (fid *Fid) IncRef() {
	fid.Lock()
	fid.refcount++
	fid.Unlock()
}

// Decrease the reference count for the fid. When the
// reference count reaches 0, the fid is no longer valid.
func (fid *Fid) DecRef() {
	fid.Lock()
	fid.refcount--
	n := fid.refcount
	fid.Unlock()

	if n > 0 {
		return
	}

	conn := fid.Fconn
	conn.Lock()
	delete(conn.Fidpool, fid.fid)
	conn.Unlock()

	if fop, ok := (conn.Srv.ops).(FidOps); ok {
		fop.FidDestroy(fid)
	}
}
