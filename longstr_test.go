// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import (
	"bytes"
	"strings"
	"testing"
)

// A message carries a string's length in two bytes, so the Pack functions
// refuse a string longer than MAXSTR bytes, which would make the length
// disagree with the bytes that follow, and pack one of MAXSTR bytes.
func TestLongStrings(t *testing.T) {
	for _, tc := range []struct {
		name string
		dotu bool // unpack as 9P2000.u
		pack func(fc *Fcall, s string) error
	}{
		{"Tversion", false, func(fc *Fcall, s string) error { return PackTversion(fc, 8192, s) }},
		{"Tauth uname", false, func(fc *Fcall, s string) error { return PackTauth(fc, 1, s, "", 0, false) }},
		{"Tauth aname", false, func(fc *Fcall, s string) error { return PackTauth(fc, 1, "", s, 0, false) }},
		{"Tattach uname", false, func(fc *Fcall, s string) error { return PackTattach(fc, 1, NOFID, s, "", 0, false) }},
		{"Tattach aname", false, func(fc *Fcall, s string) error { return PackTattach(fc, 1, NOFID, "", s, 0, false) }},
		{"Twalk", false, func(fc *Fcall, s string) error { return PackTwalk(fc, 1, 2, []string{"a", s}) }},
		{"Tcreate name", false, func(fc *Fcall, s string) error { return PackTcreate(fc, 1, s, 0644, ORDWR, "", false) }},
		{"Tcreate ext", true, func(fc *Fcall, s string) error { return PackTcreate(fc, 1, "f", 0644, ORDWR, s, true) }},
		{"Rversion", false, func(fc *Fcall, s string) error { return PackRversion(fc, 8192, s) }},
		{"Rerror", true, func(fc *Fcall, s string) error { return PackRerror(fc, s, EIO, true) }},
		{"Tlcreate", false, func(fc *Fcall, s string) error { return PackTlcreate(fc, 1, s, 0, 0644, 0) }},
		{"Tsymlink name", false, func(fc *Fcall, s string) error { return PackTsymlink(fc, 1, s, "t", 0) }},
		{"Tsymlink target", false, func(fc *Fcall, s string) error { return PackTsymlink(fc, 1, "n", s, 0) }},
		{"Tmknod", false, func(fc *Fcall, s string) error { return PackTmknod(fc, 1, s, 0, 0, 0, 0) }},
		{"Trename", false, func(fc *Fcall, s string) error { return PackTrename(fc, 1, 2, s) }},
		{"Rreadlink", false, func(fc *Fcall, s string) error { return PackRreadlink(fc, s) }},
		{"Txattrwalk", false, func(fc *Fcall, s string) error { return PackTxattrwalk(fc, 1, 2, s) }},
		{"Txattrcreate", false, func(fc *Fcall, s string) error { return PackTxattrcreate(fc, 1, s, 0, 0) }},
		{"Tlock", false, func(fc *Fcall, s string) error { return PackTlock(fc, 1, &Lock{ClientID: s}) }},
		{"Tgetlock", false, func(fc *Fcall, s string) error { return PackTgetlock(fc, 1, &Lock{ClientID: s}) }},
		{"Rgetlock", false, func(fc *Fcall, s string) error { return PackRgetlock(fc, &Lock{ClientID: s}) }},
		{"Tlink", false, func(fc *Fcall, s string) error { return PackTlink(fc, 1, 2, s) }},
		{"Tmkdir", false, func(fc *Fcall, s string) error { return PackTmkdir(fc, 1, s, 0755, 0) }},
		{"Trenameat oldname", false, func(fc *Fcall, s string) error { return PackTrenameat(fc, 1, s, 2, "n") }},
		{"Trenameat newname", false, func(fc *Fcall, s string) error { return PackTrenameat(fc, 1, "o", 2, s) }},
		{"Tunlinkat", false, func(fc *Fcall, s string) error { return PackTunlinkat(fc, 1, s, 0) }},
	} {
		fc := NewFcall(1 << 20)
		if err := tc.pack(fc, strings.Repeat("x", MAXSTR+1)); err == nil {
			t.Errorf("%s: packed a string of %d bytes", tc.name, MAXSTR+1)
		}

		s := strings.Repeat("x", MAXSTR)
		if err := tc.pack(fc, s); err != nil {
			t.Errorf("%s: a string of %d bytes: %v", tc.name, MAXSTR, err)
			continue
		}
		if !bytes.Contains(fc.Pkt, append([]byte{0xff, 0xff}, s...)) {
			t.Errorf("%s: the message does not hold the string with its length", tc.name)
		}
		if _, err, _ := Unpack(fc.Pkt, tc.dotu); err != nil {
			t.Errorf("%s: unpack: %v", tc.name, err)
		}
	}
}

// A stat's size, and the stat[n] that carries it in an Rstat or a Twstat,
// are 2-byte counts: a stat longer than MAXSTR bytes in all is refused,
// and PackDir returns nil for it.
func TestLongStat(t *testing.T) {
	for _, dotu := range []bool{false, true} {
		d := &Dir{Uid: "u", Gid: "g", Muid: "m", Ext: "e"}
		d.Name = strings.Repeat("x", MAXSTR-statsz(d, dotu))
		if statsz(d, dotu) != MAXSTR {
			t.Fatalf("dotu %v: a stat of %d bytes, want %d", dotu, statsz(d, dotu), MAXSTR)
		}
		long := *d
		long.Name += "x"

		for _, tc := range []struct {
			name string
			pack func(fc *Fcall, d *Dir) error
		}{
			{"Rstat", func(fc *Fcall, d *Dir) error { return PackRstat(fc, d, dotu) }},
			{"Twstat", func(fc *Fcall, d *Dir) error { return PackTwstat(fc, 1, d, dotu) }},
		} {
			fc := NewFcall(1 << 20)
			if err := tc.pack(fc, &long); err == nil {
				t.Errorf("%s, dotu %v: packed a stat of %d bytes", tc.name, dotu, statsz(&long, dotu))
			}
			if err := tc.pack(fc, d); err != nil {
				t.Errorf("%s, dotu %v: a stat of %d bytes: %v", tc.name, dotu, MAXSTR, err)
				continue
			}
			rc, err, _ := Unpack(fc.Pkt, dotu)
			if err != nil || rc.Dir.Name != d.Name {
				t.Errorf("%s, dotu %v: unpack: %v", tc.name, dotu, err)
			}
		}

		if b := PackDir(&long, dotu); b != nil {
			t.Errorf("PackDir, dotu %v: packed a stat of %d bytes", dotu, len(b))
		}
		if b := PackDir(d, dotu); len(b) != MAXSTR {
			t.Errorf("PackDir, dotu %v: %d bytes, want %d", dotu, len(b), MAXSTR)
		}
	}
}

// PackDirent refuses an entry whose name is longer than MAXSTR bytes,
// which no buffer could hold, rather than answer that the buffer is too
// small.
func TestLongDirent(t *testing.T) {
	buf := make([]byte, 1<<17)
	if n, err := PackDirent(buf, &Dirent{Name: strings.Repeat("x", MAXSTR+1)}); err == nil {
		t.Errorf("packed a name of %d bytes into %d", MAXSTR+1, n)
	}
	name := strings.Repeat("x", MAXSTR)
	n, err := PackDirent(buf, &Dirent{Name: name})
	if err != nil {
		t.Fatalf("a name of %d bytes: %v", MAXSTR, err)
	}
	if d, _, err := UnpackDirent(buf[:n]); err != nil || d.Name != name {
		t.Errorf("unpack: %v", err)
	}
}
