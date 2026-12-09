// Copyright 2012 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"os"
	"time"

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

// futimens sets the access and modification times of the open file f, as
// utimensat(2) sets a path's. Darwin's futimens is in its C library,
// which x/sys/unix does not reach, so it uses futimes(2), which takes
// microseconds and cannot leave a time as it is: it reads the times to
// keep first.
func futimens(f *os.File, ts *[2]unix.Timespec) error {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return err
	}
	now := unix.NsecToTimespec(time.Now().UnixNano())
	var tv [2]unix.Timeval
	for i, keep := range [2]unix.Timespec{st.Atim, st.Mtim} {
		t := ts[i]
		switch t.Nsec {
		case utimeOmit:
			t = keep
		case utimeNow:
			t = now
		}
		tv[i] = unix.NsecToTimeval(t.Nano())
	}
	return unix.Futimes(int(f.Fd()), tv[:])
}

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
func lockFile(f *os.File) (*os.File, error) { return nil, unix.ENOLCK }

func setlk(f *os.File, lk *unix.Flock_t) error { return unix.ENOLCK }

func getlk(f *os.File, lk *unix.Flock_t) error { return unix.ENOLCK }
