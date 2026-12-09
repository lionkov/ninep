// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import (
	"fmt"
	"reflect"
	"testing"
)

// A msgCase is a message as its Pack function builds it, and the Fcall
// Unpack must make of it. Size, Type and Tag are checked separately.
type msgCase struct {
	name string
	dotu bool
	pack func(fc *Fcall) error
	want Fcall

	// optional is how many bytes at the end of the message may be left
	// out: a 9P2000.u Tauth or Tattach may omit n_uname.
	optional int
}

// unpacked is the Fcall Unpack starts from: no fids.
func unpacked() Fcall {
	return Fcall{Fid: NOFID, Afid: NOFID, Newfid: NOFID}
}

func testQid(n uint64) Qid {
	return Qid{Type: QTDIR, Version: uint32(n), Path: 0x1122334455667700 | n}
}

func testDir(dotu bool) Dir {
	d := Dir{
		Type:   1,
		Dev:    2,
		Qid:    testQid(3),
		Mode:   DMDIR | 0755,
		Atime:  4,
		Mtime:  5,
		Length: 6,
		Name:   "name",
		Uid:    "uid",
		Gid:    "gid",
		Muid:   "muid",
	}
	if dotu {
		d.Ext = "ext"
		d.Uidnum = 7
		d.Gidnum = 8
		d.Muidnum = 9
	} else {
		d.Uidnum, d.Gidnum, d.Muidnum = NOUID, NOUID, NOUID
	}
	d.Size = uint16(statsz(&d, dotu) - 2)
	return d
}

func msgCases() []msgCase {
	var cases []msgCase
	add := func(name string, dotu bool, pack func(*Fcall) error, want Fcall) {
		cases = append(cases, msgCase{name: name, dotu: dotu, pack: pack, want: want})
	}

	want := unpacked()
	want.Msize, want.Version = 8192, "9P2000.u"
	add("Tversion", false, func(fc *Fcall) error { return PackTversion(fc, 8192, "9P2000.u") }, want)
	add("Rversion", false, func(fc *Fcall) error { return PackRversion(fc, 8192, "9P2000.u") }, want)

	for _, dotu := range []bool{false, true} {
		u := fmt.Sprintf("/dotu=%v", dotu)
		nuname := uint32(NOUID)
		if dotu {
			nuname = 1000
		}

		want = unpacked()
		want.Afid, want.Uname, want.Aname, want.Unamenum = 5, "user", "/tree", nuname
		add("Tauth"+u, dotu, func(fc *Fcall) error {
			return PackTauth(fc, 5, "user", "/tree", 1000, dotu)
		}, want)

		want = unpacked()
		want.Fid, want.Afid, want.Uname, want.Aname, want.Unamenum = 1, 5, "user", "/tree", nuname
		add("Tattach"+u, dotu, func(fc *Fcall) error {
			return PackTattach(fc, 1, 5, "user", "/tree", 1000, dotu)
		}, want)

		want = unpacked()
		want.Error = "no such file"
		if dotu {
			want.Errornum = ENOENT
		}
		add("Rerror"+u, dotu, func(fc *Fcall) error {
			return PackRerror(fc, "no such file", ENOENT, dotu)
		}, want)

		want = unpacked()
		want.Fid, want.Name, want.Perm, want.Mode = 1, "file", DMSYMLINK|0644, ORDWR
		if dotu {
			want.Ext = "target"
		}
		add("Tcreate"+u, dotu, func(fc *Fcall) error {
			return PackTcreate(fc, 1, "file", DMSYMLINK|0644, ORDWR, "target", dotu)
		}, want)

		d := testDir(dotu)
		want = unpacked()
		want.Dir = d
		add("Rstat"+u, dotu, func(fc *Fcall) error { return PackRstat(fc, &d, dotu) }, want)

		want = unpacked()
		want.Fid, want.Dir = 1, d
		add("Twstat"+u, dotu, func(fc *Fcall) error { return PackTwstat(fc, 1, &d, dotu) }, want)
	}

	want = unpacked()
	want.Qid = testQid(1)
	add("Rauth", false, func(fc *Fcall) error { q := testQid(1); return PackRauth(fc, &q) }, want)
	add("Rattach", false, func(fc *Fcall) error { q := testQid(1); return PackRattach(fc, &q) }, want)

	want = unpacked()
	want.Oldtag = 7
	add("Tflush", false, func(fc *Fcall) error { return PackTflush(fc, 7) }, want)

	want = unpacked()
	want.Fid, want.Newfid, want.Wname = 1, 2, []string{"a", "bc"}
	add("Twalk", false, func(fc *Fcall) error { return PackTwalk(fc, 1, 2, []string{"a", "bc"}) }, want)

	want = unpacked()
	want.Fid, want.Newfid, want.Wname = 1, 2, []string{}
	add("Twalk/clone", false, func(fc *Fcall) error { return PackTwalk(fc, 1, 2, nil) }, want)

	want = unpacked()
	want.Wqid = []Qid{testQid(1), testQid(2)}
	add("Rwalk", false, func(fc *Fcall) error { return PackRwalk(fc, []Qid{testQid(1), testQid(2)}) }, want)

	want = unpacked()
	want.Fid, want.Mode = 1, OREAD|OTRUNC
	add("Topen", false, func(fc *Fcall) error { return PackTopen(fc, 1, OREAD|OTRUNC) }, want)

	want = unpacked()
	want.Qid, want.Iounit = testQid(1), 8168
	add("Ropen", false, func(fc *Fcall) error { q := testQid(1); return PackRopen(fc, &q, 8168) }, want)
	add("Rcreate", false, func(fc *Fcall) error { q := testQid(1); return PackRcreate(fc, &q, 8168) }, want)

	want = unpacked()
	want.Fid, want.Offset, want.Count = 1, 1<<40, 4096
	add("Tread", false, func(fc *Fcall) error { return PackTread(fc, 1, 1<<40, 4096) }, want)

	want = unpacked()
	want.Count, want.Data = 3, []byte("abc")
	add("Rread", false, func(fc *Fcall) error { return PackRread(fc, []byte("abc")) }, want)

	want = unpacked()
	want.Fid, want.Offset, want.Count, want.Data = 1, 1<<40, 3, []byte("abc")
	add("Twrite", false, func(fc *Fcall) error { return PackTwrite(fc, 1, 1<<40, 3, []byte("abc")) }, want)

	want = unpacked()
	want.Count = 3
	add("Rwrite", false, func(fc *Fcall) error { return PackRwrite(fc, 3) }, want)

	want = unpacked()
	want.Fid = 1
	add("Tclunk", false, func(fc *Fcall) error { return PackTclunk(fc, 1) }, want)
	add("Tremove", false, func(fc *Fcall) error { return PackTremove(fc, 1) }, want)
	add("Tstat", false, func(fc *Fcall) error { return PackTstat(fc, 1) }, want)

	want = unpacked()
	add("Rflush", false, PackRflush, want)
	add("Rclunk", false, PackRclunk, want)
	add("Rremove", false, PackRremove, want)
	add("Rwstat", false, PackRwstat, want)

	for i := range cases {
		n := cases[i].name
		if cases[i].dotu && (n == "Tauth/dotu=true" || n == "Tattach/dotu=true") {
			cases[i].optional = 4
		}
	}

	return cases
}

// pack returns the bytes of the case's message.
func (c *msgCase) packet(t testing.TB) []byte {
	fc := NewFcall(8192)
	if err := c.pack(fc); err != nil {
		t.Fatalf("%s: pack: %v", c.name, err)
	}
	return append([]byte(nil), fc.Pkt...)
}

// unpack calls Unpack and turns a panic into a test failure.
func unpack(t *testing.T, what string, buf []byte, dotu bool) (fc *Fcall, err error) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s: Unpack panicked: %v", what, r)
			fc, err = nil, fmt.Errorf("panic")
		}
	}()
	fc, err, _ = Unpack(buf, dotu)
	return fc, err
}

func TestUnpackRoundTrip(t *testing.T) {
	for _, c := range msgCases() {
		pkt := c.packet(t)
		fc, err := unpack(t, c.name, pkt, c.dotu)
		if err != nil {
			t.Errorf("%s: Unpack: %v", c.name, err)
			continue
		}

		if int(fc.Size) != len(pkt) || fc.Type != pkt[4] || fc.Tag != NOTAG {
			t.Errorf("%s: size %d type %d tag %d, want %d %d %d",
				c.name, fc.Size, fc.Type, fc.Tag, len(pkt), pkt[4], NOTAG)
		}

		got := *fc
		got.Size, got.Type, got.Tag, got.Pkt, got.Buf = 0, 0, 0, nil, nil
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// Every message cut short, with its size field saying so, must be refused,
// not crash the decoder.
func TestUnpackTruncated(t *testing.T) {
	for _, c := range msgCases() {
		pkt := c.packet(t)
		for n := 7; n < len(pkt); n++ {
			buf := append([]byte(nil), pkt[:n]...)
			pint32(uint32(n), buf)
			what := fmt.Sprintf("%s cut to %d of %d bytes", c.name, n, len(pkt))
			_, err := unpack(t, what, buf, c.dotu)
			if err == nil && n != len(pkt)-c.optional {
				t.Errorf("%s: accepted", what)
			}
		}
	}
}

// A message with bytes beyond its fields must be refused.
func TestUnpackTrailing(t *testing.T) {
	for _, c := range msgCases() {
		pkt := append(c.packet(t), 0)
		pint32(uint32(len(pkt)), pkt)
		if _, err := unpack(t, c.name+" with a trailing byte", pkt, c.dotu); err == nil {
			t.Errorf("%s with a trailing byte: accepted", c.name)
		}
	}
}

// Counts and lengths that promise more than the message holds.
func TestUnpackOverlongCounts(t *testing.T) {
	short := func(typ uint8, body ...byte) []byte {
		b := append([]byte{0, 0, 0, 0, typ, 1, 0}, body...)
		pint32(uint32(len(b)), b)
		return b
	}

	// A muid whose length runs past the end of the stat: the fields after
	// it must not arrive as zeros, which would mean uid and gid 0.
	d := NewWstatDir()
	d.Muid = "m"
	fc := NewFcall(8192)
	if err := PackTwstat(fc, 1, d, true); err != nil {
		t.Fatal(err)
	}
	twstat := append([]byte(nil), fc.Pkt...)
	muid := len(twstat) - (2 + 1 + 2 + 4 + 4 + 4) // muid[s] ext[s] n_uid n_gid n_muid
	twstat[muid] = 0xff

	for _, c := range []struct {
		name string
		buf  []byte
		dotu bool
	}{
		{"Twalk declaring 2 names, holding 1", short(Twalk, 1, 0, 0, 0, 2, 0, 0, 0, 2, 0, 1, 0, 'a'), false},
		{"Rwalk declaring 3 qids, holding none", short(Rwalk, 3, 0), false},
		{"Twalk declaring 65535 names", short(Twalk, 1, 0, 0, 0, 2, 0, 0, 0, 0xff, 0xff), false},
		{"Rread declaring 4 bytes, holding 1", short(Rread, 4, 0, 0, 0, 'a'), false},
		{"Twrite declaring 4 bytes, holding 1", short(Twrite, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4, 0, 0, 0, 'a'), false},
		{"Twrite declaring 1 byte, holding 2", short(Twrite, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 'a', 'b'), false},
		{"Rversion with an overlong version", short(Rversion, 0, 0x20, 0, 0, 9, 0, '9', 'P'), false},
		{"Twstat with an overlong muid", twstat, true},
	} {
		if _, err := unpack(t, c.name, c.buf, c.dotu); err == nil {
			t.Errorf("%s: accepted", c.name)
		}
	}
}

func FuzzUnpack(f *testing.F) {
	for _, c := range msgCases() {
		f.Add(c.packet(f), c.dotu)
	}

	f.Fuzz(func(t *testing.T, data []byte, dotu bool) {
		fc, err, n := Unpack(data, dotu)
		if err == nil && (fc == nil || n != int(fc.Size) || n > len(data)) {
			t.Fatalf("accepted with fc %v, size %d of %d bytes", fc, n, len(data))
		}
	})
}
