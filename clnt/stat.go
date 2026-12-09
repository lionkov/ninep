// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package clnt

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/lionkov/ninep"
)

// Returns the metadata for the file associated with the Fid, or an Error.
func (clnt *Clnt) Stat(fid *Fid) (*ninep.Dir, error) {
	tc := clnt.NewFcall()
	err := ninep.PackTstat(tc, fid.Fid)
	if err != nil {
		return nil, err
	}

	rc, err := clnt.Rpc(tc)
	if err != nil {
		return nil, err
	}

	return &rc.Dir, nil
}

// Returns the metadata for a named file, or an Error. On 9P2000.L it
// is made from the file's attributes as attrDir makes it.
func (clnt *Clnt) FStat(path string) (*ninep.Dir, error) {
	fid, err := clnt.FWalk(path)
	if err != nil {
		return nil, err
	}

	var d *ninep.Dir
	if clnt.Dotl {
		name := "/"
		if p := strings.Trim(path, "/"); p != "" {
			name = p[strings.LastIndex(p, "/")+1:]
		}
		d, err = clnt.attrDir(fid, name)
	} else {
		d, err = clnt.Stat(fid)
	}
	clnt.Clunk(fid)
	return d, err
}

// attrDir returns a 9P2000.u stat of the file of fid, called name, made
// from its 9P2000.L attributes. Its owner and group are named by their
// numbers, and a symlink's extension, its target, takes a Treadlink.
func (clnt *Clnt) attrDir(fid *Fid, name string) (*ninep.Dir, error) {
	a, err := clnt.Getattr(fid, ninep.GABASIC)
	if err != nil {
		return nil, err
	}

	d := &ninep.Dir{
		Qid:     a.Qid,
		Mode:    ninep.DirMode(a.Mode),
		Atime:   uint32(a.Atime.Sec),
		Mtime:   uint32(a.Mtime.Sec),
		Length:  a.Size,
		Name:    name,
		Uid:     strconv.FormatUint(uint64(a.Uid), 10),
		Gid:     strconv.FormatUint(uint64(a.Gid), 10),
		Uidnum:  a.Uid,
		Gidnum:  a.Gid,
		Muidnum: ninep.NOUID,
	}

	switch a.Mode & ninep.SIFMT {
	case ninep.SIFLNK:
		if d.Ext, err = clnt.Readlink(fid); err != nil {
			return nil, err
		}
	case ninep.SIFCHR:
		d.Ext = fmt.Sprintf("c %d %d", ninep.LinuxMajor(a.Rdev), ninep.LinuxMinor(a.Rdev))
	case ninep.SIFBLK:
		d.Ext = fmt.Sprintf("b %d %d", ninep.LinuxMajor(a.Rdev), ninep.LinuxMinor(a.Rdev))
	}
	return d, nil
}

// size returns the size of the file of fid.
func (clnt *Clnt) size(fid *Fid) (uint64, error) {
	if clnt.Dotl {
		a, err := clnt.Getattr(fid, ninep.GASIZE)
		if err != nil {
			return 0, err
		}
		return a.Size, nil
	}

	d, err := clnt.Stat(fid)
	if err != nil {
		return 0, err
	}
	return d.Length, nil
}

// Modifies the data of the file associated with the Fid, or an Error.
func (clnt *Clnt) Wstat(fid *Fid, dir *ninep.Dir) error {
	tc := clnt.NewFcall()
	err := ninep.PackTwstat(tc, fid.Fid, dir, clnt.Dotu)
	if err != nil {
		return err
	}

	_, err = clnt.Rpc(tc)
	return err
}

// FSync syncs the file for a fid. On 9P2000.L it sends a Tfsync, for which
// the fid must be open; otherwise it sends a NewWstatDir, i.e. a Dir with
// all fields set to 'not set'.
func (clnt *Clnt) FSync(fid *Fid) error {
	if clnt.Dotl {
		_, err := clnt.rpc(func(tc *ninep.Fcall) error { return ninep.PackTfsync(tc, fid.Fid, 0) })
		return err
	}
	return clnt.Wstat(fid, ninep.NewWstatDir())
}

// Rename renames the file for a fid, with a Twstat, which 9P2000.L does
// not have: see Lrename and Renameat.
func (clnt *Clnt) Rename(fid *Fid, name string) error {
	d := ninep.NewWstatDir()
	d.Name = name
	return clnt.Wstat(fid, d)
}
