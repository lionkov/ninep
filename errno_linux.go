// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import "syscall"

// LinuxErrno returns the Linux number of the host's errno e. 9P2000.u and
// 9P2000.L carry Linux's errnos, whatever system the server runs on; on
// Linux the numbers are the host's own.
func LinuxErrno(e syscall.Errno) uint32 { return uint32(e) }

// HostErrno returns the host's errno for the Linux errno e, or 0 if the
// host has none.
func HostErrno(e uint32) syscall.Errno { return syscall.Errno(e) }
