// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import "syscall"

// LinuxErrno returns the Linux number of the host's errno e. 9P2000.u and
// 9P2000.L carry Linux's errnos, whatever system the server runs on.
// Darwin and Linux agree on 1 through 34 except 11; an errno Linux has no
// counterpart for is EIO.
func LinuxErrno(e syscall.Errno) uint32 {
	if n, ok := darwinToLinux[e]; ok {
		return n
	}

	if e >= 1 && e <= syscall.ERANGE {
		return uint32(e)
	}

	return EIO
}

// HostErrno returns the host's errno for the Linux errno e, or 0 if the
// host has none.
func HostErrno(e uint32) syscall.Errno {
	if d, ok := linuxToDarwin[e]; ok {
		return d
	}

	if e >= 1 && e <= uint32(syscall.ERANGE) && e != 11 {
		return syscall.Errno(e)
	}

	return 0
}

// The errnos whose numbers differ, with the Linux number of each. The
// table is npfs's (libnpfs/sys-Darwin.c).
var darwinToLinux = map[syscall.Errno]uint32{
	syscall.EDEADLK:         35,
	syscall.EAGAIN:          11,
	syscall.EINPROGRESS:     115,
	syscall.EALREADY:        114,
	syscall.ENOTSOCK:        88,
	syscall.EDESTADDRREQ:    89,
	syscall.EMSGSIZE:        90,
	syscall.EPROTOTYPE:      91,
	syscall.ENOPROTOOPT:     92,
	syscall.EPROTONOSUPPORT: 93,
	syscall.ESOCKTNOSUPPORT: 94,
	syscall.ENOTSUP:         95,
	syscall.EPFNOSUPPORT:    96,
	syscall.EAFNOSUPPORT:    97,
	syscall.EADDRINUSE:      98,
	syscall.EADDRNOTAVAIL:   99,
	syscall.ENETDOWN:        100,
	syscall.ENETUNREACH:     101,
	syscall.ENETRESET:       102,
	syscall.ECONNABORTED:    103,
	syscall.ECONNRESET:      104,
	syscall.ENOBUFS:         105,
	syscall.EISCONN:         106,
	syscall.ENOTCONN:        107,
	syscall.ESHUTDOWN:       108,
	syscall.ETOOMANYREFS:    109,
	syscall.ETIMEDOUT:       110,
	syscall.ECONNREFUSED:    111,
	syscall.ELOOP:           40,
	syscall.ENAMETOOLONG:    36,
	syscall.EHOSTDOWN:       112,
	syscall.EHOSTUNREACH:    113,
	syscall.ENOTEMPTY:       39,
	syscall.EUSERS:          87,
	syscall.EDQUOT:          122,
	syscall.ESTALE:          116,
	syscall.EREMOTE:         66,
	syscall.ENOLCK:          37,
	syscall.ENOSYS:          38,
	syscall.EOVERFLOW:       75,
	syscall.ECANCELED:       125,
	syscall.EIDRM:           43,
	syscall.ENOMSG:          42,
	syscall.EILSEQ:          84,
	syscall.EBADMSG:         74,
	syscall.EMULTIHOP:       72,
	syscall.ENODATA:         61,
	syscall.ENOLINK:         67,
	syscall.ENOSR:           63,
	syscall.ENOSTR:          60,
	syscall.EPROTO:          71,
	syscall.ETIME:           62,
	syscall.EOPNOTSUPP:      95,
	syscall.ENOTRECOVERABLE: 131,
	syscall.EOWNERDEAD:      130,
	syscall.ENOATTR:         61,  // what getxattr reports for a missing attribute
	syscall.EPROCLIM:        11,  // fork limit: Linux says EAGAIN
	syscall.EBADRPC:         EIO, // RPC failures have no Linux equivalent;
	syscall.ERPCMISMATCH:    EIO, // they are I/O errors as far as a
	syscall.EPROGUNAVAIL:    EIO, // caller can tell
	syscall.EPROGMISMATCH:   EIO,
	syscall.EPROCUNAVAIL:    EIO,
	syscall.EFTYPE:          EINVAL, // inappropriate type
	syscall.EAUTH:           EACCES,
	syscall.ENEEDAUTH:       EACCES,
	syscall.EPWROFF:         EIO, // device is off
	syscall.EDEVERR:         EIO,
	syscall.EBADEXEC:        8, // the four Mach-O load failures
	syscall.EBADARCH:        8, // are all ENOEXEC on Linux
	syscall.ESHLIBVERS:      8,
	syscall.EBADMACHO:       8,
	syscall.ENOPOLICY:       EINVAL,
	syscall.Errno(106):      105, // EQFULL, output queue full, which syscall names only for arm64: ENOBUFS
}

// linuxToDarwin inverts darwinToLinux for the Linux errnos Darwin numbers
// differently. Where several Darwin errnos share a Linux one, the one
// that means what Linux's does stands for it.
var linuxToDarwin = func() map[uint32]syscall.Errno {
	m := make(map[uint32]syscall.Errno)
	for d, l := range darwinToLinux {
		if l > uint32(syscall.ERANGE) || l == 11 {
			m[l] = d
		}
	}

	m[11] = syscall.EAGAIN   // not EPROCLIM
	m[61] = syscall.ENOATTR  // not ENODATA: Linux's getxattr says ENODATA
	m[95] = syscall.ENOTSUP  // not EOPNOTSUPP, which Darwin keeps for sockets
	m[105] = syscall.ENOBUFS // not EQFULL
	return m
}()
