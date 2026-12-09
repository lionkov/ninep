// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package nullfs

import (
	"sort"

	"github.com/lionkov/ninep"
	"github.com/lionkov/ninep/srv"
)

const (
	Qroot     = 'r'
	Qnull     = 'n'
	Qzero     = 'z'
	Qnoaccess = 'N'
)

type NullFS struct {
	srv.Srv
}

type NullFile struct {
	Name string
	*ninep.Qid
}

type Fid struct {
	NullFile
}

var (
	rsrv    NullFS
	dirQids = map[string]*ninep.Qid{
		".":        &ninep.Qid{Type: ninep.QTDIR, Version: 0777, Path: Qroot},
		"null":     &ninep.Qid{Type: 0, Version: 0666, Path: Qnull},
		"zero":     &ninep.Qid{Type: 0, Version: 0444, Path: Qzero},
		"noaccess": &ninep.Qid{Type: 0, Version: 0, Path: Qnoaccess},
	}
	// Verify that we correctly implement ReqOps
	_ = srv.ReqOps(&NullFS{})

	// dirNames holds the names in dirQids in a fixed order. A directory
	// read at a nonzero offset continues an earlier one, so every read
	// must lay out the entries the same way.
	dirNames = sortedNames(dirQids)
)

func sortedNames(m map[string]*ninep.Qid) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (f *NullFS) Read(r *srv.Req) {
	var count int

	if err := ninep.InitRread(r.Rc, r.Tc.Count); err != nil {
		r.RespondError(err)
		return
	}
	fid := r.Fid.Aux.(*Fid)

	switch fid.Qid.Path {
	case Qroot:
		var err error
		if count, err = readDir(r.Rc.Data, r.Tc.Offset, r.Conn.Dotu); err != nil {
			r.RespondError(err)
			return
		}
	case Qzero:
		// The buffer may be recycled from an earlier response.
		count = int(r.Tc.Count)
		for i := range r.Rc.Data[:count] {
			r.Rc.Data[i] = 0
		}
	}
	ninep.SetRreadCount(r.Rc, uint32(count))
	r.Respond()
}

// readDir copies into buf the root directory entries that start at offset,
// as many whole entries as fit, and returns the number of bytes copied.
// 9P requires a directory read to return whole entries, so offset must be
// the start of an entry or the end of the directory. The entries are packed
// in 9P2000.u format if dotu is true.
func readDir(buf []byte, offset uint64, dotu bool) (int, error) {
	entries := make([][]byte, len(dirNames))
	for i, name := range dirNames {
		q := dirQids[name]
		entries[i] = ninep.PackDir(&ninep.Dir{
			Qid:  *q,
			Type: uint16(q.Type),
			Mode: uint32(q.Type) | q.Version,
			Name: name,
			Uid:  "root",
			Gid:  "root",
		}, dotu)
	}

	i := 0
	var start uint64
	for ; i < len(entries) && start < offset; i++ {
		start += uint64(len(entries[i]))
	}
	if start != offset {
		return 0, srv.Ebadoffset
	}

	count := 0
	for ; i < len(entries) && count+len(entries[i]) <= len(buf); i++ {
		count += copy(buf[count:], entries[i])
	}
	if count == 0 && i < len(entries) {
		return 0, &ninep.Error{Err: "too small read size for dir entry", Errornum: ninep.EINVAL}
	}

	return count, nil
}

func (*NullFS) Clunk(req *srv.Req) { req.RespondRclunk() }

// Write handles writes for writeable files and always succeeds.
// Only the null files has w so we don't bother checking Path.
func (f *NullFS) Write(r *srv.Req) {
	r.RespondRwrite(r.Tc.Count)
}

func (f *NullFS) Walk(req *srv.Req) {
	tc := req.Tc

	if len(tc.Wname) > 1 && tc.Qid.Type != ninep.QTDIR {
		req.RespondError(ninep.ENOENT)
		return
	}

	// The most common case is walking from '.', so we initialize to '.' and fix it up
	// later if needed.
	if req.Newfid.Aux == nil {
		req.Newfid.Aux = &Fid{NullFile: NullFile{Name: ".", Qid: dirQids["."]}}
	}

	if len(tc.Wname) == 0 {
		req.RespondRwalk([]ninep.Qid{})
		return
	}

	if q, ok := dirQids[tc.Wname[0]]; !ok {
		req.RespondError(ninep.ENOENT)
	} else {
		req.Newfid.Aux.(*Fid).Name = tc.Wname[0]
		req.Newfid.Aux.(*Fid).Qid = q
		req.RespondRwalk([]ninep.Qid{*q})
	}
}

func (f *NullFS) Create(r *srv.Req) {
	r.RespondError(srv.Eperm)
}

func (f *NullFS) Open(r *srv.Req) {
	r.RespondRopen(r.Fid.Aux.(*Fid).Qid, 0)
}

func (f *NullFS) Remove(r *srv.Req) {
	r.RespondError(srv.Eperm)
}

func (f *NullFS) Stat(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	d := &ninep.Dir{
		Qid:  *fid.Qid,
		Type: uint16(fid.Type),
		Mode: uint32(fid.Type) | fid.Version,
		Name: fid.Name,
		Uid:  "root",
		Gid:  "root",
	}
	req.RespondRstat(d)
}

func (f *NullFS) Wstat(r *srv.Req) {
	r.RespondError(srv.Eperm)
}

func (*NullFS) Attach(req *srv.Req) {

	if req.Afid != nil {
		req.RespondError(srv.Enoauth)
		return
	}

	req.Fid.Aux = &Fid{NullFile: NullFile{Name: ".", Qid: dirQids["."]}}

	req.RespondRattach(dirQids["."])
}

func NewNullFS(debug int) (*NullFS, error) {
	f := &NullFS{}
	f.Dotu = true
	f.Debuglevel = debug
	return f, nil
}
