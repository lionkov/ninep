// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package srv

import (
	"os"
	"strings"
	"testing"

	"github.com/lionkov/ninep"
)

func TestRerrorText(t *testing.T) {
	for _, tc := range []struct {
		ename string
		size  int
		dotu  bool
		want  string
	}{
		{"short", 100, false, "short"},
		{"0123456789abcdef", 20, false, "0123456789a"}, // 20 less size, type, tag and length
		{"0123456789abcdef", 20, true, "0123456"},      // and the errno
		{"abcdé", 14, false, "abcd"},                   // not half of é
		{"error", 5, false, ""},
		{strings.Repeat("x", ninep.MAXSTR+10), 1 << 20, false, strings.Repeat("x", ninep.MAXSTR)},
	} {
		if got := rerrorText(tc.ename, tc.size, tc.dotu); got != tc.want {
			t.Errorf("rerrorText(%.20q, %d, %v) = %.20q (%d bytes), want %.20q (%d bytes)",
				tc.ename, tc.size, tc.dotu, got, len(got), tc.want, len(tc.want))
		}
	}
}

// An error message longer than a reply can carry reaches the client as
// much of it as fits, in a well-formed Rerror, with its errno.
func TestRespondLongError(t *testing.T) {
	user := ninep.OsUsers.Uid2User(os.Geteuid())
	if user == nil {
		t.Skip("cannot look up the current user")
	}
	for _, ver := range []string{"9P2000", "9P2000.u"} {
		ops := newDotlOps()
		s := newTestServer(t, ops)
		s.Dotu = true
		c := connectTestClient(t, s)
		if v := c.negotiate(ver); v != ver {
			t.Fatalf("negotiated %q, want %q", v, ver)
		}
		c.ok("attach", ninep.Rattach, func(fc *ninep.Fcall) error {
			return ninep.PackTattach(fc, 1, ninep.NOFID, user.Name(), "", uint32(user.Id()), c.dotu)
		})

		long := strings.Repeat("e", 10000) // longer than the client's msize of 8192
		rc := c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTstat(fc, 1) },
			func(req *Req) { req.RespondError(&ninep.Error{Err: long, Errornum: ninep.EIO}) })
		want := 8192 - 9
		if c.dotu {
			want -= 4
		}
		if rc.Type != ninep.Rerror || rc.Error != long[:want] || (c.dotu && rc.Errornum != ninep.EIO) {
			t.Errorf("%s: %.40v, a message of %d bytes; want Rerror with %d bytes", ver, rc, len(rc.Error), want)
		}
	}
}

// No reply is longer than the msize the client negotiated: one that would
// be is an Rerror.
func TestReplyWithinMsize(t *testing.T) {
	c, ops := startDotl(t)
	long := strings.Repeat("x", 9000) // longer than the client's msize of 8192
	rc := c.served(ops, func(fc *ninep.Fcall) error { return ninep.PackTreadlink(fc, 1) },
		func(req *Req) { req.RespondRreadlink(long) })
	if rc.Type != ninep.Rlerror {
		t.Errorf("a reply longer than msize: got %.40v, want Rlerror", rc)
	}
}
