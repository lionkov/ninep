// Copyright 2012 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"os"

	"github.com/lionkov/ninep"
	"golang.org/x/sys/unix"
)

// The timestamps utimensat leaves as they are, or sets to the present:
// <sys/stat.h>'s UTIME_OMIT and UTIME_NOW, which x/sys/unix does not
// define for Darwin.
const (
	utimeOmit = -2
	utimeNow  = -1
)

// errNoAttr is getxattr's errno for an attribute the file does not have.
const errNoAttr = unix.ENOATTR

// The 9P2000.L open flags only Linux has, with its own value for each.
var osOpenFlags []openFlag

// Darwin's fdatasync is not in x/sys/unix; fsync does more.
func fdatasync(f *os.File) error { return f.Sync() }

// The magic number Linux gives a 9P filesystem: Darwin's f_type is an
// index of its own, which would mean nothing to a Linux client.
const v9fsMagic = 0x01021997

func statfsOf(s *unix.Statfs_t) ninep.Statfs {
	return ninep.Statfs{
		Type:    v9fsMagic,
		Bsize:   s.Bsize,
		Blocks:  s.Blocks,
		Bfree:   s.Bfree,
		Bavail:  s.Bavail,
		Files:   s.Files,
		Ffree:   s.Ffree,
		Fsid:    uint64(uint32(s.Fsid.Val[0])) | uint64(uint32(s.Fsid.Val[1]))<<32,
		Namelen: 255, // NAME_MAX of APFS and HFS+; Darwin's statfs does not say
	}
}

// Darwin has no locks of an open file description, and a process's
// locks would neither keep one client from another, all being the
// server's, nor survive the close of any other file the server has open
// on the same file.
func setlk(f *os.File, lk *unix.Flock_t) error { return unix.ENOLCK }

func getlk(f *os.File, lk *unix.Flock_t) error { return unix.ENOLCK }
