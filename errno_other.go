// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !linux && !darwin

package ninep

import "syscall"

// LinuxErrno returns the Linux number of the host's errno e. 9P2000.u and
// 9P2000.L carry Linux's errnos, whatever system the server runs on.
// Without a table for this system, only 1 through 34 except 11, which Unix
// systems number alike, keep their numbers; any other errno is EIO.
func LinuxErrno(e syscall.Errno) uint32 {
	if e >= 1 && e <= 34 && e != 11 {
		return uint32(e)
	}

	return EIO
}

// HostErrno returns the host's errno for the Linux errno e, or 0 if the
// host has none: without a table for this system, only 1 through 34
// except 11 have one.
func HostErrno(e uint32) syscall.Errno {
	if e >= 1 && e <= 34 && e != 11 {
		return syscall.Errno(e)
	}

	return 0
}
