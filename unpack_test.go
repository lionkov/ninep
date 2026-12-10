// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import (
	"fmt"
	"reflect"
	"strings"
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
	// out: a 9P2000.u Tauth or Tattach may omit n_uname, a Tfsync its
	// datasync.
	optional int
}

// unpacked is the Fcall Unpack starts from: no fids.
func unpacked() Fcall {
	return Fcall{Fid: NOFID, Afid: NOFID, Newfid: NOFID, Dfid: NOFID}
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

	// 9P2000.L
	q := testQid(1)

	want = unpacked()
	want.Errornum = ENOENT
	add("Rlerror", false, func(fc *Fcall) error { return PackRlerror(fc, ENOENT) }, want)

	want = unpacked()
	want.Fid = 1
	add("Tstatfs", false, func(fc *Fcall) error { return PackTstatfs(fc, 1) }, want)
	add("Treadlink", false, func(fc *Fcall) error { return PackTreadlink(fc, 1) }, want)

	st := Statfs{Type: 0x01021997, Bsize: 4096, Blocks: 1 << 33, Bfree: 2, Bavail: 3, Files: 4, Ffree: 5, Fsid: 6, Namelen: 255}
	want = unpacked()
	want.Statfs = st
	add("Rstatfs", false, func(fc *Fcall) error { return PackRstatfs(fc, &st) }, want)

	want = unpacked()
	want.Fid, want.Flags = 1, LORDWR|LOTRUNC|LOAPPEND
	add("Tlopen", false, func(fc *Fcall) error { return PackTlopen(fc, 1, LORDWR|LOTRUNC|LOAPPEND) }, want)

	want = unpacked()
	want.Qid, want.Iounit = q, 8168
	add("Rlopen", false, func(fc *Fcall) error { return PackRlopen(fc, &q, 8168) }, want)
	add("Rlcreate", false, func(fc *Fcall) error { return PackRlcreate(fc, &q, 8168) }, want)

	want = unpacked()
	want.Fid, want.Name, want.Flags, want.Perm, want.Ngid = 1, "file", LOWRONLY|LOCREATE|LOEXCL, 0100644, 100
	add("Tlcreate", false, func(fc *Fcall) error {
		return PackTlcreate(fc, 1, "file", LOWRONLY|LOCREATE|LOEXCL, 0100644, 100)
	}, want)

	want = unpacked()
	want.Fid, want.Name, want.Target, want.Ngid = 1, "link", "../target", 100
	add("Tsymlink", false, func(fc *Fcall) error { return PackTsymlink(fc, 1, "link", "../target", 100) }, want)

	want = unpacked()
	want.Qid = q
	add("Rsymlink", false, func(fc *Fcall) error { return PackRsymlink(fc, &q) }, want)
	add("Rmknod", false, func(fc *Fcall) error { return PackRmknod(fc, &q) }, want)
	add("Rmkdir", false, func(fc *Fcall) error { return PackRmkdir(fc, &q) }, want)

	want = unpacked()
	want.Fid, want.Name, want.Perm, want.Major, want.Minor, want.Ngid = 1, "null", 020666, 1, 3, 100
	add("Tmknod", false, func(fc *Fcall) error { return PackTmknod(fc, 1, "null", 020666, 1, 3, 100) }, want)

	want = unpacked()
	want.Fid, want.Dfid, want.Name = 1, 2, "new"
	add("Trename", false, func(fc *Fcall) error { return PackTrename(fc, 1, 2, "new") }, want)

	want = unpacked()
	want.Target = "/a/b"
	add("Rreadlink", false, func(fc *Fcall) error { return PackRreadlink(fc, "/a/b") }, want)

	want = unpacked()
	want.Fid, want.Mask = 1, GAALL
	add("Tgetattr", false, func(fc *Fcall) error { return PackTgetattr(fc, 1, GAALL) }, want)

	attr := Attr{
		Valid: GABASIC, Qid: q, Mode: 040755, Uid: 1000, Gid: 100, Nlink: 2, Rdev: 3,
		Size: 1 << 40, Blksize: 4096, Blocks: 8,
		Atime: Timespec{1, 2}, Mtime: Timespec{3, 4}, Ctime: Timespec{5, 6}, Btime: Timespec{7, 8},
		Gen: 9, DataVersion: 10,
	}
	want = unpacked()
	want.Attr = attr
	add("Rgetattr", false, func(fc *Fcall) error { return PackRgetattr(fc, &attr) }, want)

	sa := SetAttr{
		Valid: SAMODE | SAUID | SAGID | SASIZE | SAATIME | SAMTIME | SAATIMESET,
		Mode:  0644, Uid: 1000, Gid: 100, Size: 1 << 40, Atime: Timespec{1, 2}, Mtime: Timespec{3, 4},
	}
	want = unpacked()
	want.Fid, want.SetAttr = 1, sa
	add("Tsetattr", false, func(fc *Fcall) error { return PackTsetattr(fc, 1, &sa) }, want)

	want = unpacked()
	want.Fid, want.Newfid, want.Name = 1, 2, "user.comment"
	add("Txattrwalk", false, func(fc *Fcall) error { return PackTxattrwalk(fc, 1, 2, "user.comment") }, want)

	want = unpacked()
	want.AttrSize = 1 << 16
	add("Rxattrwalk", false, func(fc *Fcall) error { return PackRxattrwalk(fc, 1<<16) }, want)

	want = unpacked()
	want.Fid, want.Name, want.AttrSize, want.Flags = 1, "user.comment", 5, XATTRCREATE
	add("Txattrcreate", false, func(fc *Fcall) error {
		return PackTxattrcreate(fc, 1, "user.comment", 5, XATTRCREATE)
	}, want)

	want = unpacked()
	want.Fid, want.Offset, want.Count = 1, 7, 4096
	add("Treaddir", false, func(fc *Fcall) error { return PackTreaddir(fc, 1, 7, 4096) }, want)

	want = unpacked()
	want.Count, want.Data = 3, []byte("abc")
	add("Rreaddir", false, func(fc *Fcall) error { return PackRreaddir(fc, []byte("abc")) }, want)

	want = unpacked()
	want.Fid, want.Datasync = 1, 1
	add("Tfsync", false, func(fc *Fcall) error { return PackTfsync(fc, 1, 1) }, want)

	lock := Lock{Type: LTWRLCK, Flags: LFBLOCK, Start: 1, Length: 2, ProcID: 3, ClientID: "host"}
	want = unpacked()
	want.Fid, want.Lock = 1, lock
	add("Tlock", false, func(fc *Fcall) error { return PackTlock(fc, 1, &lock) }, want)

	want = unpacked()
	want.LockStatus = LSBLOCKED
	add("Rlock", false, func(fc *Fcall) error { return PackRlock(fc, LSBLOCKED) }, want)

	getlock := lock
	getlock.Flags = 0
	want = unpacked()
	want.Fid, want.Lock = 1, getlock
	add("Tgetlock", false, func(fc *Fcall) error { return PackTgetlock(fc, 1, &lock) }, want)

	want = unpacked()
	want.Lock = getlock
	add("Rgetlock", false, func(fc *Fcall) error { return PackRgetlock(fc, &lock) }, want)

	want = unpacked()
	want.Dfid, want.Fid, want.Name = 2, 1, "hard"
	add("Tlink", false, func(fc *Fcall) error { return PackTlink(fc, 2, 1, "hard") }, want)

	want = unpacked()
	want.Fid, want.Name, want.Perm, want.Ngid = 1, "dir", 0755, 100
	add("Tmkdir", false, func(fc *Fcall) error { return PackTmkdir(fc, 1, "dir", 0755, 100) }, want)

	want = unpacked()
	want.Fid, want.Oldname, want.Dfid, want.Name = 1, "old", 2, "new"
	add("Trenameat", false, func(fc *Fcall) error { return PackTrenameat(fc, 1, "old", 2, "new") }, want)

	want = unpacked()
	want.Fid, want.Name, want.Flags = 1, "dir", ATREMOVEDIR
	add("Tunlinkat", false, func(fc *Fcall) error { return PackTunlinkat(fc, 1, "dir", ATREMOVEDIR) }, want)

	want = unpacked()
	add("Rrename", false, PackRrename, want)
	add("Rsetattr", false, PackRsetattr, want)
	add("Rxattrcreate", false, PackRxattrcreate, want)
	add("Rfsync", false, PackRfsync, want)
	add("Rlink", false, PackRlink, want)
	add("Rrenameat", false, PackRrenameat, want)
	add("Runlinkat", false, PackRunlinkat, want)

	for i := range cases {
		switch n := cases[i].name; n {
		case "Tauth/dotu=true", "Tattach/dotu=true", "Tfsync":
			cases[i].optional = 4 // n_uname, datasync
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

// Every message has a String of its own.
func TestFcallString(t *testing.T) {
	for _, c := range msgCases() {
		fc, err := unpack(t, c.name, c.packet(t), c.dotu)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if s := fc.String(); strings.HasPrefix(s, "invalid call") {
			t.Errorf("%s: String is %q", c.name, s)
		}
	}
}

func TestDirents(t *testing.T) {
	ents := []Dirent{
		{Qid: testQid(1), Offset: 1, Type: DTDIR, Name: "dir"},
		{Qid: testQid(2), Offset: 2, Type: DTREG, Name: "file"},
		{Qid: testQid(3), Offset: 1 << 62, Type: DTLNK, Name: ""},
	}

	fc := NewFcall(8192)
	if err := InitRreaddir(fc, 100); err != nil {
		t.Fatal(err)
	}
	n := 0
	for i := range ents {
		m, err := PackDirent(fc.Data[n:], &ents[i])
		if err != nil || m == 0 {
			t.Fatalf("entry %d does not fit: %v", i, err)
		}
		n += m
	}
	SetRreaddirCount(fc, uint32(n))

	rc, err := unpack(t, "Rreaddir", fc.Pkt, false)
	if err != nil {
		t.Fatalf("Unpack: %v", err)
	}
	if rc.Type != Rreaddir || int(rc.Count) != n {
		t.Fatalf("got %v, want Rreaddir with %d bytes", rc, n)
	}

	b := rc.Data
	for i := range ents {
		var d *Dirent
		if d, b, err = UnpackDirent(b); err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
		if *d != ents[i] {
			t.Errorf("entry %d: got %+v, want %+v", i, *d, ents[i])
		}
	}
	if len(b) != 0 {
		t.Errorf("%d bytes left after the entries", len(b))
	}

	// An entry is written whole or not at all, and read whole or not
	// at all.
	buf := make([]byte, 64)
	need, _ := PackDirent(buf, &ents[1])
	if m, _ := PackDirent(buf[:need-1], &ents[1]); m != 0 {
		t.Errorf("PackDirent wrote an entry into %d bytes, which needs %d", need-1, need)
	}
	for i := 0; i < need; i++ {
		if _, _, err := UnpackDirent(buf[:i]); err == nil {
			t.Errorf("UnpackDirent accepted %d of %d bytes", i, need)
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
