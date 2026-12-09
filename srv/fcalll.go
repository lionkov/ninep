// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package srv

import (
	"github.com/lionkov/ninep"
)

// The 9P2000.L requests. Process has refused them on any other connection
// and looked up Fid and Dfid; each handler checks what else it can before
// the file server sees the request.

// The largest extended attribute value Txattrcreate may declare: Linux's
// XATTR_SIZE_MAX, which no Linux client exceeds. The value is held in
// memory until its fid is clunked.
const xattrSizeMax = 64 * 1024

var errXattrBig error = &ninep.Error{Err: "extended attribute value too large", Errornum: ninep.E2BIG}
var errXattrRange error = &ninep.Error{Err: "write outside the extended attribute's declared size", Errornum: ninep.EINVAL}
var errXattrShort error = &ninep.Error{Err: "extended attribute value shorter than its declared size", Errornum: ninep.EINVAL}
var errBadFlags error = &ninep.Error{Err: "invalid flags", Errornum: ninep.EINVAL}
var errBadLock error = &ninep.Error{Err: "invalid lock type", Errornum: ninep.EINVAL}

func opsL(req *Req) ReqOpsL { return req.Conn.Srv.ops.(ReqOpsL) }

// plainFid reports whether fid stands for a file, not an extended
// attribute, and refuses the request with Ebaduse if it does not.
func plainFid(req *Req, fid *Fid) bool {
	if fid.xattr != nil {
		req.RespondError(Ebaduse)
		return false
	}
	return true
}

// dirFid reports whether fid is a directory a name can be made in or
// removed from, and refuses the request if it is not.
func dirFid(req *Req, fid *Fid) bool {
	if !plainFid(req, fid) {
		return false
	}
	if fid.Type&ninep.QTDIR == 0 {
		req.RespondError(Enotdir)
		return false
	}
	return true
}

// newName reports whether name can be created, and refuses the request
// with Ebadname if it cannot.
func newName(req *Req, name string) bool {
	if !validName(name, false) {
		req.RespondError(Ebadname)
		return false
	}
	return true
}

// omodeL returns the 9P2000 open mode that the LO* flags of a Tlopen or
// Tlcreate amount to, which srv checks reads and writes against, and
// false for the access mode LONOACCESS, which permits neither.
func omodeL(flags uint32) (uint8, bool) {
	var mode uint8
	switch flags & ninep.LOACCMODE {
	case ninep.LORDONLY:
		mode = ninep.OREAD
	case ninep.LOWRONLY:
		mode = ninep.OWRITE
	case ninep.LORDWR:
		mode = ninep.ORDWR
	default:
		return 0, false
	}

	if flags&ninep.LOTRUNC != 0 {
		mode |= ninep.OTRUNC
	}
	if flags&ninep.LOAPPEND != 0 {
		mode |= ninep.OAPPEND
	}
	return mode, true
}

// answered reports whether the request's response is the reply rtype and
// will be sent: the post handlers act only on what the client is told.
func (req *Req) answered(rtype uint8) bool {
	return req.Rc != nil && req.Rc.Type == rtype && !req.flushed()
}

func (srv *Srv) statfs(req *Req) {
	if plainFid(req, req.Fid) {
		opsL(req).Statfs(req)
	}
}

func (srv *Srv) lopen(req *Req) {
	fid := req.Fid
	if fid.opened {
		req.RespondError(Eopen)
		return
	}

	mode, ok := omodeL(req.Tc.Flags)
	if !ok {
		req.RespondError(errBadFlags)
		return
	}

	if fid.Type&ninep.QTDIR != 0 && mode&3 != ninep.OREAD {
		req.RespondError(Eisdir)
		return
	}

	fid.Omode = mode
	opsL(req).Lopen(req)
}

// An Rlopen opens the fid; a refused Tlopen leaves it as it was.
func (srv *Srv) lopenPost(req *Req) {
	if req.Fid != nil && req.answered(ninep.Rlopen) {
		req.Fid.opened = true
	}
}

func (srv *Srv) lcreate(req *Req) {
	fid := req.Fid
	if fid.opened {
		req.RespondError(Eopen)
		return
	}

	if !dirFid(req, fid) || !newName(req, req.Tc.Name) {
		return
	}

	mode, ok := omodeL(req.Tc.Flags)
	if !ok {
		req.RespondError(errBadFlags)
		return
	}

	fid.Omode = mode
	opsL(req).Lcreate(req)
}

// After an Rlcreate the fid stands for the new file, open.
func (srv *Srv) lcreatePost(req *Req) {
	if req.Fid != nil && req.answered(ninep.Rlcreate) {
		req.Fid.Type = req.Rc.Qid.Type
		req.Fid.opened = true
	}
}

func (srv *Srv) symlink(req *Req) {
	if dirFid(req, req.Fid) && newName(req, req.Tc.Name) {
		opsL(req).Symlink(req)
	}
}

func (srv *Srv) mknod(req *Req) {
	if dirFid(req, req.Fid) && newName(req, req.Tc.Name) {
		opsL(req).Mknod(req)
	}
}

func (srv *Srv) mkdir(req *Req) {
	if dirFid(req, req.Fid) && newName(req, req.Tc.Name) {
		opsL(req).Mkdir(req)
	}
}

func (srv *Srv) rename(req *Req) {
	if plainFid(req, req.Fid) && dirFid(req, req.Dfid) && newName(req, req.Tc.Name) {
		opsL(req).Rename(req)
	}
}

func (srv *Srv) renameat(req *Req) {
	tc := req.Tc
	if dirFid(req, req.Fid) && dirFid(req, req.Dfid) &&
		newName(req, tc.Oldname) && newName(req, tc.Name) {
		opsL(req).Renameat(req)
	}
}

func (srv *Srv) link(req *Req) {
	if plainFid(req, req.Fid) && dirFid(req, req.Dfid) && newName(req, req.Tc.Name) {
		opsL(req).Link(req)
	}
}

func (srv *Srv) unlinkat(req *Req) {
	if !dirFid(req, req.Fid) || !newName(req, req.Tc.Name) {
		return
	}

	if req.Tc.Flags&^ninep.ATREMOVEDIR != 0 {
		req.RespondError(errBadFlags)
		return
	}

	opsL(req).Unlinkat(req)
}

func (srv *Srv) readlink(req *Req) {
	if plainFid(req, req.Fid) {
		opsL(req).Readlink(req)
	}
}

func (srv *Srv) getattr(req *Req) {
	if plainFid(req, req.Fid) {
		opsL(req).Getattr(req)
	}
}

func (srv *Srv) setattr(req *Req) {
	if plainFid(req, req.Fid) {
		opsL(req).Setattr(req)
	}
}

func (srv *Srv) fsync(req *Req) {
	if plainFid(req, req.Fid) {
		opsL(req).Fsync(req)
	}
}

func (srv *Srv) readdir(req *Req) {
	tc := req.Tc
	fid := req.Fid
	if tc.Count > req.Conn.Msize-ninep.IOHDRSZ {
		req.RespondError(Etoolarge)
		return
	}

	if !plainFid(req, fid) {
		return
	}

	if !fid.opened || fid.Omode&3 == ninep.OWRITE || fid.Type&ninep.QTDIR == 0 {
		req.RespondError(Ebaduse)
		return
	}

	opsL(req).Readdir(req)
}

func (srv *Srv) lock(req *Req) {
	if !lockFid(req) {
		return
	}

	switch req.Tc.Lock.Type {
	case ninep.LTRDLCK, ninep.LTWRLCK, ninep.LTUNLCK:
	default:
		req.RespondError(errBadLock)
		return
	}

	if req.Tc.Lock.Flags&^(ninep.LFBLOCK|ninep.LFRECLAIM) != 0 {
		req.RespondError(errBadFlags)
		return
	}

	opsL(req).Lock(req)
}

func (srv *Srv) getlock(req *Req) {
	if !lockFid(req) {
		return
	}

	switch req.Tc.Lock.Type {
	case ninep.LTRDLCK, ninep.LTWRLCK:
	default:
		req.RespondError(errBadLock)
		return
	}

	opsL(req).Getlock(req)
}

// A lock is taken on an open file.
func lockFid(req *Req) bool {
	if !plainFid(req, req.Fid) {
		return false
	}
	if !req.Fid.opened {
		req.RespondError(Ebaduse)
		return false
	}
	return true
}

func (srv *Srv) xattrwalk(req *Req) {
	tc := req.Tc
	conn := req.Conn
	if !plainFid(req, req.Fid) {
		return
	}

	// The attribute fid is always a new one.
	if req.Newfid = conn.FidNew(tc.Newfid); req.Newfid == nil {
		req.RespondError(Einuse)
		return
	}

	req.Newfid.User = req.Fid.User
	opsL(req).Xattrwalk(req)
}

// After an Rxattrwalk the new fid holds the value, open for reading, and
// stays in the pool.
func (srv *Srv) xattrwalkPost(req *Req) {
	if req.Newfid == nil || !req.answered(ninep.Rxattrwalk) {
		return
	}

	nfid := req.Newfid
	nfid.Lock()
	nfid.xattr = &xattr{value: req.xattrValue}
	nfid.Unlock()
	nfid.opened = true
	nfid.Omode = ninep.OREAD
	nfid.IncRef()
	req.xattrValue = nil
}

func (srv *Srv) xattrcreate(req *Req) {
	tc := req.Tc
	fid := req.Fid
	if fid.opened {
		req.RespondError(Eopen)
		return
	}

	if !plainFid(req, fid) {
		return
	}

	if tc.Name == "" {
		req.RespondError(Ebadname)
		return
	}

	if tc.Flags&^(ninep.XATTRCREATE|ninep.XATTRREPLACE) != 0 {
		req.RespondError(errBadFlags)
		return
	}

	if tc.AttrSize > xattrSizeMax {
		req.RespondError(errXattrBig)
		return
	}

	opsL(req).Xattrcreate(req)
}

// After an Rxattrcreate the fid stands for the attribute, open for
// writing its value; the type it had was the file's.
func (srv *Srv) xattrcreatePost(req *Req) {
	if req.Fid == nil || !req.answered(ninep.Rxattrcreate) {
		return
	}

	tc := req.Tc
	fid := req.Fid
	fid.Lock()
	fid.xattr = &xattr{
		create: true,
		name:   tc.Name,
		flags:  tc.Flags,
		value:  make([]byte, tc.AttrSize),
	}
	fid.Unlock()
	fid.Type = ninep.QTFILE
	fid.opened = true
	fid.Omode = ninep.OWRITE
}

// xattrRead serves a Tread of an attribute fid from the value it holds.
func (srv *Srv) xattrRead(req *Req) {
	tc := req.Tc
	fid := req.Fid
	fid.Lock()
	x := fid.xattr
	if x.create {
		fid.Unlock()
		req.RespondError(Ebaduse)
		return
	}

	var data []byte
	if tc.Offset < uint64(len(x.value)) {
		data = x.value[tc.Offset:]
		if uint64(len(data)) > uint64(tc.Count) {
			data = data[:tc.Count]
		}
	}
	err := ninep.PackRread(req.Rc, data)
	fid.Unlock()
	req.respond(err)
}

// xattrWrite fills the value of a Txattrcreate fid. The value cannot grow
// past the size Txattrcreate declared.
func (srv *Srv) xattrWrite(req *Req) {
	tc := req.Tc
	fid := req.Fid
	fid.Lock()
	x := fid.xattr
	if !x.create {
		fid.Unlock()
		req.RespondError(Ebaduse)
		return
	}

	size := uint64(len(x.value))
	if tc.Offset > size || uint64(len(tc.Data)) > size-tc.Offset {
		fid.Unlock()
		req.RespondError(errXattrRange)
		return
	}

	copy(x.value[tc.Offset:], tc.Data)
	if end := int(tc.Offset) + len(tc.Data); end > x.written {
		x.written = end
	}
	fid.Unlock()
	req.RespondRwrite(uint32(len(tc.Data)))
}

// xattrClunk ends an attribute fid. A Txattrwalk fid holds nothing the
// file server needs to hear of. A Txattrcreate fid's value, if the writes
// filled it, is the file server's to set.
func (srv *Srv) xattrClunk(req *Req) {
	fid := req.Fid
	fid.Lock()
	x := fid.xattr
	complete := x.written == len(x.value)
	fid.Unlock()

	switch {
	case !x.create:
		req.RespondRclunk()
	case !complete:
		req.RespondError(errXattrShort)
	default:
		opsL(req).Xattrcommit(req)
	}
}
