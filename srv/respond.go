// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package srv

import (
	"errors"
	"fmt"
	"syscall"
	"unicode/utf8"

	"github.com/lionkov/ninep"
)

// Respond to the request with Rerror message, or with Rlerror on a
// 9P2000.L connection. The errno is the Errornum of a *ninep.Error, which
// is Linux's, or the Linux number of a syscall.Errno that err wraps, as
// the os package's errors do; any other error is EIO.
func (req *Req) RespondError(err interface{}) {
	ename, errno := errorParts(err)
	if req.Conn.Dotl {
		// An Rlerror's errno is all it carries, and 0 would say there
		// was no error.
		if errno == 0 {
			errno = ninep.EIO
		}
		ninep.PackRlerror(req.Rc, errno)
	} else {
		size := min(len(req.Rc.Buf), int(req.Conn.Msize))
		ninep.PackRerror(req.Rc, rerrorText(ename, size, req.Conn.Dotu), errno, req.Conn.Dotu)
	}
	req.Respond()
}

// rerrorText returns as much of the error message ename as an Rerror of
// at most size bytes can carry, and no more than ninep.MAXSTR bytes, cut
// at the start of a character. Its errno, which a 9P2000.u Rerror
// carries as well, is what a program acts on; the message is for people,
// and its start says the most.
func rerrorText(ename string, size int, dotu bool) string {
	n := size - (4 + 1 + 2 + 2) /* size[4] type[1] tag[2] ename[s] */
	if dotu {
		n -= 4 /* errno[4] */
	}
	n = max(0, min(n, ninep.MAXSTR))
	if len(ename) <= n {
		return ename
	}
	for n > 0 && !utf8.RuneStart(ename[n]) {
		n--
	}
	return ename[:n]
}

// respond sends the response a Pack function made, or the error it
// returned.
func (req *Req) respond(err error) {
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

func errorParts(err interface{}) (ename string, errno uint32) {
	switch e := err.(type) {
	case *ninep.Error:
		return e.Err, e.Errornum
	case error:
		var en syscall.Errno
		if errors.As(e, &en) {
			return e.Error(), ninep.LinuxErrno(en)
		}
		return e.Error(), ninep.EIO
	default:
		return fmt.Sprintf("%v", e), ninep.EIO
	}
}

// Respond to the request with Rversion message
func (req *Req) RespondRversion(msize uint32, version string) {
	err := ninep.PackRversion(req.Rc, msize, version)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rauth message
func (req *Req) RespondRauth(aqid *ninep.Qid) {
	err := ninep.PackRauth(req.Rc, aqid)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rflush message
func (req *Req) RespondRflush() {
	err := ninep.PackRflush(req.Rc)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rattach message
func (req *Req) RespondRattach(aqid *ninep.Qid) {
	err := ninep.PackRattach(req.Rc, aqid)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rwalk message
func (req *Req) RespondRwalk(wqids []ninep.Qid) {
	err := ninep.PackRwalk(req.Rc, wqids)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Ropen message
func (req *Req) RespondRopen(qid *ninep.Qid, iounit uint32) {
	err := ninep.PackRopen(req.Rc, qid, iounit)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rcreate message
func (req *Req) RespondRcreate(qid *ninep.Qid, iounit uint32) {
	err := ninep.PackRcreate(req.Rc, qid, iounit)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rread message
func (req *Req) RespondRread(data []byte) {
	err := ninep.PackRread(req.Rc, data)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rwrite message
func (req *Req) RespondRwrite(count uint32) {
	err := ninep.PackRwrite(req.Rc, count)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rclunk message
func (req *Req) RespondRclunk() {
	err := ninep.PackRclunk(req.Rc)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rremove message
func (req *Req) RespondRremove() {
	err := ninep.PackRremove(req.Rc)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rstat message
func (req *Req) RespondRstat(st *ninep.Dir) {
	err := ninep.PackRstat(req.Rc, st, req.Conn.Dotu)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rwstat message
func (req *Req) RespondRwstat() {
	err := ninep.PackRwstat(req.Rc)
	if err != nil {
		req.RespondError(err)
	} else {
		req.Respond()
	}
}

// Respond to the request with Rstatfs message (9P2000.L)
func (req *Req) RespondRstatfs(st *ninep.Statfs) {
	req.respond(ninep.PackRstatfs(req.Rc, st))
}

// Respond to the request with Rlopen message (9P2000.L)
func (req *Req) RespondRlopen(qid *ninep.Qid, iounit uint32) {
	req.respond(ninep.PackRlopen(req.Rc, qid, iounit))
}

// Respond to the request with Rlcreate message (9P2000.L)
func (req *Req) RespondRlcreate(qid *ninep.Qid, iounit uint32) {
	req.respond(ninep.PackRlcreate(req.Rc, qid, iounit))
}

// Respond to the request with Rsymlink message (9P2000.L)
func (req *Req) RespondRsymlink(qid *ninep.Qid) {
	req.respond(ninep.PackRsymlink(req.Rc, qid))
}

// Respond to the request with Rmknod message (9P2000.L)
func (req *Req) RespondRmknod(qid *ninep.Qid) {
	req.respond(ninep.PackRmknod(req.Rc, qid))
}

// Respond to the request with Rrename message (9P2000.L)
func (req *Req) RespondRrename() {
	req.respond(ninep.PackRrename(req.Rc))
}

// Respond to the request with Rreadlink message (9P2000.L)
func (req *Req) RespondRreadlink(target string) {
	req.respond(ninep.PackRreadlink(req.Rc, target))
}

// Respond to the request with Rgetattr message (9P2000.L)
func (req *Req) RespondRgetattr(attr *ninep.Attr) {
	req.respond(ninep.PackRgetattr(req.Rc, attr))
}

// Respond to the request with Rsetattr message (9P2000.L)
func (req *Req) RespondRsetattr() {
	req.respond(ninep.PackRsetattr(req.Rc))
}

// Respond to a Txattrwalk with Rxattrwalk message and the attribute's
// value, which srv keeps with the new fid to serve its reads (9P2000.L).
func (req *Req) RespondRxattrwalk(value []byte) {
	req.xattrValue = value
	req.respond(ninep.PackRxattrwalk(req.Rc, uint64(len(value))))
}

// Respond to the request with Rxattrcreate message (9P2000.L)
func (req *Req) RespondRxattrcreate() {
	req.respond(ninep.PackRxattrcreate(req.Rc))
}

// Respond to the request with Rreaddir message holding data, entries
// packed with ninep.PackDirent (9P2000.L). A file server can instead pack
// the entries in place, with ninep.InitRreaddir and SetRreaddirCount, and
// call Respond.
func (req *Req) RespondRreaddir(data []byte) {
	req.respond(ninep.PackRreaddir(req.Rc, data))
}

// Respond to the request with Rfsync message (9P2000.L)
func (req *Req) RespondRfsync() {
	req.respond(ninep.PackRfsync(req.Rc))
}

// Respond to the request with Rlock message and an LS* status (9P2000.L)
func (req *Req) RespondRlock(status uint8) {
	req.respond(ninep.PackRlock(req.Rc, status))
}

// Respond to the request with Rgetlock message (9P2000.L)
func (req *Req) RespondRgetlock(lock *ninep.Lock) {
	req.respond(ninep.PackRgetlock(req.Rc, lock))
}

// Respond to the request with Rlink message (9P2000.L)
func (req *Req) RespondRlink() {
	req.respond(ninep.PackRlink(req.Rc))
}

// Respond to the request with Rmkdir message (9P2000.L)
func (req *Req) RespondRmkdir(qid *ninep.Qid) {
	req.respond(ninep.PackRmkdir(req.Rc, qid))
}

// Respond to the request with Rrenameat message (9P2000.L)
func (req *Req) RespondRrenameat() {
	req.respond(ninep.PackRrenameat(req.Rc))
}

// Respond to the request with Runlinkat message (9P2000.L)
func (req *Req) RespondRunlinkat() {
	req.respond(ninep.PackRunlinkat(req.Rc))
}
