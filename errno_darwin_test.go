// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import (
	"syscall"
	"testing"
)

func TestLinuxErrnoDarwin(t *testing.T) {
	for _, c := range []struct {
		darwin syscall.Errno
		linux  uint32
	}{
		{syscall.EPERM, 1},
		{syscall.EACCES, 13},
		{syscall.ERANGE, 34},
		{syscall.EDEADLK, 35}, // 11 on Darwin
		{syscall.EAGAIN, 11},  // 35 on Darwin
		{syscall.ENOTEMPTY, 39},
		{syscall.ENOSYS, 38},
		{syscall.ENOTSUP, 95},
		{syscall.EOPNOTSUPP, 95},
		{syscall.ENOATTR, 61},
		{syscall.Errno(9999), EIO},
	} {
		if got := LinuxErrno(c.darwin); got != c.linux {
			t.Errorf("LinuxErrno(%d %v) = %d, want %d", c.darwin, c.darwin, got, c.linux)
		}
	}
}
