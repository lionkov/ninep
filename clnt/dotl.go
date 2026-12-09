// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package clnt

import (
	"bytes"

	"github.com/lionkov/ninep"
)

// The low-level methods of the 9P2000.L messages, each the request and
// reply of one message; a server that does not speak 9P2000.L refuses
// them. Modes are Linux's (ninep.SIF* and the permission bits), open
// flags ninep.LO*, and errors carry Linux's errnos.

// rpc sends the request pack makes and returns the reply, or an Error.
func (clnt *Clnt) rpc(pack func(*ninep.Fcall) error) (*ninep.Fcall, error) {
	tc := clnt.NewFcall()
	if err := pack(tc); err != nil {
		return nil, err
	}
	return clnt.Rpc(tc)
}

// omode returns the 9P2000 open mode the 9P2000.L open flags amount to.
func omode(flags uint32) uint8 {
	var mode uint8
	switch flags & ninep.LOACCMODE {
	case ninep.LOWRONLY:
		mode = ninep.OWRITE
	case ninep.LORDWR:
		mode = ninep.ORDWR
	default:
		mode = ninep.OREAD
	}
	if flags&ninep.LOTRUNC != 0 {
		mode |= ninep.OTRUNC
	}
	return mode
}

// Returns the statistics of the filesystem that holds the file of fid.
func (clnt *Clnt) Statfs(fid *Fid) (*ninep.Statfs, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTstatfs(tc, fid.Fid) })
	if err != nil {
		return nil, err
	}
	return &rc.Statfs, nil
}

// Opens the file of fid with the open flags.
func (clnt *Clnt) Lopen(fid *Fid, flags uint32) error {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTlopen(tc, fid.Fid, flags) })
	if err != nil {
		return err
	}

	fid.Qid = rc.Qid
	fid.Iounit = clnt.iounit(rc.Iounit)
	fid.Mode = omode(flags)
	return nil
}

// Creates name, with mode and the group gid, in the directory of fid, and
// opens it with the open flags; fid then stands for the new file.
func (clnt *Clnt) Lcreate(fid *Fid, name string, flags, mode, gid uint32) error {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error {
		return ninep.PackTlcreate(tc, fid.Fid, name, flags, mode, gid)
	})
	if err != nil {
		return err
	}

	fid.Qid = rc.Qid
	fid.Iounit = clnt.iounit(rc.Iounit)
	fid.Mode = omode(flags)
	return nil
}

// Makes name, in the directory of dfid, a symlink to target with the
// group gid. Returns its qid, or an Error.
func (clnt *Clnt) Symlink(dfid *Fid, name, target string, gid uint32) (*ninep.Qid, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTsymlink(tc, dfid.Fid, name, target, gid) })
	if err != nil {
		return nil, err
	}
	return &rc.Qid, nil
}

// Makes name, in the directory of dfid, a file of the type and
// permissions mode gives, a device numbered major, minor, with the group
// gid. Returns its qid, or an Error.
func (clnt *Clnt) Mknod(dfid *Fid, name string, mode, major, minor, gid uint32) (*ninep.Qid, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error {
		return ninep.PackTmknod(tc, dfid.Fid, name, mode, major, minor, gid)
	})
	if err != nil {
		return nil, err
	}
	return &rc.Qid, nil
}

// Makes the directory name, with mode and the group gid, in the
// directory of dfid. Returns its qid, or an Error.
func (clnt *Clnt) Mkdir(dfid *Fid, name string, mode, gid uint32) (*ninep.Qid, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTmkdir(tc, dfid.Fid, name, mode, gid) })
	if err != nil {
		return nil, err
	}
	return &rc.Qid, nil
}

// Renames the file of fid to name in the directory of dfid, with a
// Trename. (Rename renames with a Twstat, as 9P2000 does.)
func (clnt *Clnt) Lrename(fid, dfid *Fid, name string) error {
	_, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTrename(tc, fid.Fid, dfid.Fid, name) })
	return err
}

// Renames oldname in the directory of olddir to newname in the directory
// of newdir.
func (clnt *Clnt) Renameat(olddir *Fid, oldname string, newdir *Fid, newname string) error {
	_, err := clnt.rpc(func(tc *ninep.Fcall) error {
		return ninep.PackTrenameat(tc, olddir.Fid, oldname, newdir.Fid, newname)
	})
	return err
}

// Removes name from the directory of dfid; with the flag
// ninep.ATREMOVEDIR, name must be a directory, and otherwise must not.
func (clnt *Clnt) Unlinkat(dfid *Fid, name string, flags uint32) error {
	_, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTunlinkat(tc, dfid.Fid, name, flags) })
	return err
}

// Makes name, in the directory of dfid, a hard link to the file of fid.
func (clnt *Clnt) Link(dfid, fid *Fid, name string) error {
	_, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTlink(tc, dfid.Fid, fid.Fid, name) })
	return err
}

// Returns the target of the symlink of fid, or an Error.
func (clnt *Clnt) Readlink(fid *Fid) (string, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTreadlink(tc, fid.Fid) })
	if err != nil {
		return "", err
	}
	return rc.Target, nil
}

// Returns the attributes of the file of fid that mask (ninep.GA*) asks
// for, and any others the server gives, or an Error.
func (clnt *Clnt) Getattr(fid *Fid, mask uint64) (*ninep.Attr, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTgetattr(tc, fid.Fid, mask) })
	if err != nil {
		return nil, err
	}
	return &rc.Attr, nil
}

// Changes the attributes of the file of fid that sa.Valid (ninep.SA*)
// names.
func (clnt *Clnt) Setattr(fid *Fid, sa *ninep.SetAttr) error {
	_, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTsetattr(tc, fid.Fid, sa) })
	return err
}

// Reads the entries of the open directory of fid from offset, 0 or the
// Offset of an entry an earlier Readdir returned, that fit in count
// bytes. Returns them, none at the end of the directory, or an Error.
func (clnt *Clnt) Readdir(fid *Fid, offset uint64, count uint32) ([]ninep.Dirent, error) {
	if count > fid.Iounit {
		count = fid.Iounit
	}

	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTreaddir(tc, fid.Fid, offset, count) })
	if err != nil {
		return nil, err
	}

	var ents []ninep.Dirent
	for b := rc.Data; len(b) > 0; {
		d, rest, err := ninep.UnpackDirent(b)
		if err != nil {
			return nil, err
		}
		ents = append(ents, *d)
		b = rest
	}
	return ents, nil
}

// Takes or releases the lock lk of the open file of fid, with a Tlock,
// for the owner that lk.ClientID and lk.ProcID name: a process of a
// client, whose locks, as fcntl(2)'s, conflict with other owners' but
// not with its own. Returns the status (ninep.LS*), or an Error. (Lock is
// the Clnt's mutex.)
func (clnt *Clnt) Llock(fid *Fid, lk *ninep.Lock) (uint8, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTlock(tc, fid.Fid, lk) })
	if err != nil {
		return 0, err
	}
	return rc.LockStatus, nil
}

// Returns the lock that would keep lk's owner from taking lk of the open
// file of fid, or lk with the type ninep.LTUNLCK if none would, or an
// Error.
func (clnt *Clnt) Getlock(fid *Fid, lk *ninep.Lock) (*ninep.Lock, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTgetlock(tc, fid.Fid, lk) })
	if err != nil {
		return nil, err
	}
	return &rc.Lock, nil
}

// Makes newfid stand for the extended attribute name of the file of fid,
// or for the list of its attributes' names if name is empty, open for
// reading. Returns the size of the value, or an Error.
func (clnt *Clnt) Xattrwalk(fid, newfid *Fid, name string) (uint64, error) {
	rc, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTxattrwalk(tc, fid.Fid, newfid.Fid, name) })
	if err != nil {
		return 0, err
	}

	newfid.walked = true
	newfid.User = fid.User
	newfid.Iounit = clnt.iounit(0)
	newfid.Mode = ninep.OREAD
	return rc.AttrSize, nil
}

// Makes fid, which must not be open, stand for the extended attribute
// name of its file, open for writing the size bytes of its value; the
// clunk of fid sets the attribute, with the flags (ninep.XATTR*), once the
// value is written. A size of 0 removes the attribute.
func (clnt *Clnt) Xattrcreate(fid *Fid, name string, size uint64, flags uint32) error {
	_, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTxattrcreate(tc, fid.Fid, name, size, flags) })
	if err != nil {
		return err
	}

	fid.Iounit = clnt.iounit(0)
	fid.Mode = ninep.OWRITE
	return nil
}

// Returns the value of the extended attribute name of the file of fid,
// or, if name is empty, the names of its attributes, each ended by a NUL.
func (clnt *Clnt) Getxattr(fid *Fid, name string) ([]byte, error) {
	xfid := clnt.FidAlloc()
	size, err := clnt.Xattrwalk(fid, xfid, name)
	defer clnt.Clunk(xfid)
	if err != nil {
		return nil, err
	}

	value := make([]byte, 0, size)
	for uint64(len(value)) < size {
		b, err := clnt.Read(xfid, uint64(len(value)), uint32(min(size-uint64(len(value)), uint64(xfid.Iounit))))
		if err != nil {
			return nil, err
		}
		if len(b) == 0 {
			break
		}
		value = append(value, b...)
	}
	return value, nil
}

// Returns the names of the extended attributes of the file of fid.
func (clnt *Clnt) Listxattr(fid *Fid) ([]string, error) {
	list, err := clnt.Getxattr(fid, "")
	if err != nil {
		return nil, err
	}

	var names []string
	for _, name := range bytes.Split(list, []byte{0}) {
		if len(name) > 0 {
			names = append(names, string(name))
		}
	}
	return names, nil
}

// Sets the extended attribute name of the file of fid, which must not be
// open, to value with the flags (ninep.XATTR*). An empty value removes
// the attribute.
func (clnt *Clnt) Setxattr(fid *Fid, name string, value []byte, flags uint32) error {
	xfid := clnt.FidAlloc()
	if _, err := clnt.Walk(fid, xfid, nil); err != nil {
		clnt.Clunk(xfid)
		return err
	}
	xfid.User = fid.User

	err := clnt.Xattrcreate(xfid, name, uint64(len(value)), flags)
	for off := 0; err == nil && off < len(value); {
		var n int
		if n, err = clnt.Write(xfid, value[off:], uint64(off)); err == nil && n == 0 {
			err = &ninep.Error{Err: "short write of an extended attribute", Errornum: ninep.EIO}
		}
		off += n
	}

	// The clunk sets the attribute, and fails if it cannot.
	if cerr := clnt.Clunk(xfid); err == nil {
		err = cerr
	}
	return err
}

// Removes the extended attribute name of the file of fid, which must not
// be open.
func (clnt *Clnt) Removexattr(fid *Fid, name string) error {
	return clnt.Setxattr(fid, name, nil, 0)
}
