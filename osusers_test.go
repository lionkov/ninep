// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import "testing"

// OsUsers must be ready before its first use. It used to be created lazily
// by Gid2Group, which raced with goroutines reading the variable.
func TestOsUsersInitialized(t *testing.T) {
	if OsUsers == nil {
		t.Fatal("OsUsers is nil before first use")
	}
}
