// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import "testing"

// HostErrno inverts LinuxErrno: an errno the host has goes there and
// back unchanged.
func TestHostErrno(t *testing.T) {
	for e := uint32(1); e < 140; e++ {
		if h := HostErrno(e); h != 0 && LinuxErrno(h) != e {
			t.Errorf("Linux errno %d: host %d, which is Linux %d", e, h, LinuxErrno(h))
		}
	}
}
