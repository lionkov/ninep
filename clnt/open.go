// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package clnt

import (
	"github.com/lionkov/ninep"
	"strings"
)

// Opens the file associated with the fid. Returns nil if
// the operation is successful.
func (clnt *Clnt) Open(fid *Fid, mode uint8) error {
	tc := clnt.NewFcall()
	err := ninep.PackTopen(tc, fid.Fid, mode)
	if err != nil {
		return err
	}

	rc, err := clnt.Rpc(tc)
	if err != nil {
		return err
	}

	fid.Qid = rc.Qid
	fid.Iounit = clnt.iounit(rc.Iounit)
	fid.Mode = mode
	return nil
}

// Creates a file in the directory associated with the fid. Returns nil
// if the operation is successful.
func (clnt *Clnt) Create(fid *Fid, name string, perm uint32, mode uint8, ext string) error {
	tc := clnt.NewFcall()
	err := ninep.PackTcreate(tc, fid.Fid, name, perm, mode, ext, clnt.Dotu)
	if err != nil {
		return err
	}

	rc, err := clnt.Rpc(tc)
	if err != nil {
		return err
	}

	fid.Qid = rc.Qid
	fid.Iounit = clnt.iounit(rc.Iounit)
	fid.Mode = mode
	return nil
}

// Creates and opens a named file, with the permissions perm, a 9P2000 or
// 9P2000.u mode. On 9P2000.L it makes only files and directories.
// Returns the file if the operation is successful, or an Error.
func (clnt *Clnt) FCreate(path string, perm uint32, mode uint8) (*File, error) {
	n := strings.LastIndex(path, "/")
	if n < 0 {
		n = 0
	}

	fid, err := clnt.FWalk(path[0:n])
	if err != nil {
		return nil, err
	}

	if path[n] == '/' {
		n++
	}

	if clnt.Dotl {
		return clnt.lcreate(fid, path[n:], perm, mode)
	}

	err = clnt.Create(fid, path[n:], perm, mode, "")
	if err != nil {
		clnt.Clunk(fid)
		return nil, err
	}

	return &File{fid: fid}, nil
}

// Opens a named file. Returns the opened file, or an Error.
func (clnt *Clnt) FOpen(path string, mode uint8) (*File, error) {
	fid, err := clnt.FWalk(path)
	if err != nil {
		return nil, err
	}

	if clnt.Dotl {
		return clnt.lopen(fid, mode)
	}

	err = clnt.Open(fid, mode)
	if err != nil {
		clnt.Clunk(fid)
		return nil, err
	}

	return &File{fid: fid}, nil
}

var errRclose = &ninep.Error{Err: "9P2000.L has no ORCLOSE", Errornum: ninep.EINVAL}
var errSpecial = &ninep.Error{Err: "FCreate makes only files and directories on 9P2000.L", Errornum: ninep.EINVAL}

// lflags returns the 9P2000.L open flags of the 9P2000 open mode mode.
func lflags(mode uint8) (uint32, error) {
	if mode&ninep.ORCLOSE != 0 {
		return 0, errRclose
	}

	var flags uint32
	switch mode & 3 {
	case ninep.OWRITE:
		flags = ninep.LOWRONLY
	case ninep.ORDWR:
		flags = ninep.LORDWR
	default:
		flags = ninep.LORDONLY // OREAD, OEXEC
	}
	if mode&ninep.OTRUNC != 0 {
		flags |= ninep.LOTRUNC
	}
	if mode&ninep.OAPPEND != 0 {
		flags |= ninep.LOAPPEND
	}
	return flags, nil
}

// lopen opens fid, walked to a file, with the 9P2000 open mode mode as
// FOpen does on 9P2000.L, and returns its File. On failure it clunks fid.
func (clnt *Clnt) lopen(fid *Fid, mode uint8) (*File, error) {
	flags, err := lflags(mode)
	if err != nil {
		clnt.Clunk(fid)
		return nil, err
	}

	file := &File{fid: fid}
	if fid.Qid.Type&ninep.QTDIR != 0 {
		file.dirfid = clnt.FidAlloc()
		if _, err := clnt.Walk(fid, file.dirfid, nil); err != nil {
			file.Close()
			return nil, err
		}
		file.dirfid.User = fid.User
		file.dirfid.Qid = fid.Qid
	}

	if err := clnt.Lopen(fid, flags); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

// lcreate makes name in the directory of fid with the 9P2000 permissions
// perm and opens it with the open mode mode, as FCreate does on 9P2000.L.
// The new file's group is the user's first. On failure it clunks fid.
func (clnt *Clnt) lcreate(fid *Fid, name string, perm uint32, mode uint8) (*File, error) {
	gid := ninep.NOUID
	if fid.User != nil {
		if groups := fid.User.Groups(); len(groups) > 0 && groups[0] != nil {
			gid = uint32(groups[0].Id())
		}
	}

	flags, err := lflags(mode)
	switch {
	case err != nil:
	case perm&(ninep.DMSYMLINK|ninep.DMLINK|ninep.DMDEVICE|ninep.DMNAMEDPIPE|ninep.DMSOCKET) != 0:
		err = errSpecial
	case perm&ninep.DMDIR != 0:
		// 9P2000's create opens the directory it makes.
		var qids []ninep.Qid
		if _, err = clnt.Mkdir(fid, name, ninep.LinuxMode(perm, ""), gid); err == nil {
			if qids, err = clnt.Walk(fid, fid, []string{name}); err == nil {
				fid.Qid = qids[0]
				return clnt.lopen(fid, mode)
			}
		}
	default:
		if err = clnt.Lcreate(fid, name, flags, ninep.LinuxMode(perm, ""), gid); err == nil {
			return &File{fid: fid}, nil
		}
	}

	clnt.Clunk(fid)
	return nil, err
}
