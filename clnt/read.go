// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package clnt

import (
	"github.com/lionkov/ninep"
	"io"
)

// Reads count bytes starting from offset from the file associated with the fid.
// Returns a slice with the data read, if the operation was successful, or an
// Error.
func (clnt *Clnt) Read(fid *Fid, offset uint64, count uint32) ([]byte, error) {
	if count > fid.Iounit {
		count = fid.Iounit
	}

	tc := clnt.NewFcall()
	err := ninep.PackTread(tc, fid.Fid, offset, count)
	if err != nil {
		return nil, err
	}

	rc, err := clnt.Rpc(tc)
	if err != nil {
		return nil, err
	}

	return rc.Data, nil
}

// Reads up to len(buf) bytes from the File. Returns the number
// of bytes read, or an Error.
func (file *File) Read(buf []byte) (int, error) {
	n, err := file.ReadAt(buf, int64(file.offset))
	if err == nil {
		file.offset += uint64(n)
	}

	return n, err
}

// Reads up to len(buf) bytes from the file starting from offset.
// Returns the number of bytes read, or an Error.
func (file *File) ReadAt(buf []byte, offset int64) (int, error) {
	b, err := file.fid.Clnt.Read(file.fid, uint64(offset), uint32(len(buf)))
	if err != nil {
		return 0, err
	}

	if len(b) == 0 {
		return 0, io.EOF
	}

	copy(buf, b)
	return len(b), nil
}

// Reads exactly len(buf) bytes from the File starting from offset.
// Returns the number of bytes read (could be less than len(buf) if
// end-of-file is reached), or an Error.
func (file *File) Readn(buf []byte, offset uint64) (int, error) {
	ret := 0
	for len(buf) > 0 {
		n, err := file.ReadAt(buf, int64(offset))
		if err != nil {
			return 0, err
		}

		if n == 0 {
			break
		}

		buf = buf[n:]
		offset += uint64(n)
		ret += n
	}

	return ret, nil
}

// Reads the content of the directory associated with the File.
// Returns an array of maximum num entries (if num is 0, returns
// all entries from the directory), and io.EOF with the last of them.
// If the operation fails, returns an Error. On 9P2000.L the entries are
// made as FStat makes them, which takes a walk to each, and the File must
// come from FOpen.
func (file *File) Readdir(num int) ([]*ninep.Dir, error) {
	if file.fid.Clnt.Dotl {
		return file.readdirL(num)
	}

	buf := make([]byte, file.fid.Clnt.Msize-ninep.IOHDRSZ)
	dirs := file.pending
	file.pending = nil
	for num == 0 || len(dirs) < num {
		n, err := file.Read(buf)
		if err != nil && err != io.EOF {
			return dirs, err
		}

		if n == 0 {
			return dirs, io.EOF
		}

		for b := buf[:n]; len(b) > 0; {
			d, rest, _, perr := ninep.UnpackDir(b, file.Fid().Clnt.Dotu)
			if perr != nil {
				// If we have unpacked anything, it is almost certainly
				// a too-short buffer. So return what we got.
				if len(dirs) > 0 {
					return dirs, nil
				}
				return nil, perr
			}

			dirs = append(dirs, d)
			b = rest
		}
	}

	// The read's offset has passed the entries beyond num.
	if num > 0 && len(dirs) > num {
		file.pending = dirs[num:]
		dirs = dirs[:num]
	}
	return dirs, nil
}

var errNoDirfid = &ninep.Error{Err: "Readdir of a 9P2000.L directory needs a File from FOpen", Errornum: ninep.EINVAL}
var errNotDotl = &ninep.Error{Err: "Dirents needs 9P2000.L", Errornum: ninep.ENOSYS}

// readdirL is Readdir on 9P2000.L. It lists the directory with Treaddir,
// leaving out "." and "..", and walks to each file for its attributes;
// a file removed since the listing is left out too.
func (file *File) readdirL(num int) ([]*ninep.Dir, error) {
	clnt := file.fid.Clnt
	if file.dirfid == nil {
		return nil, errNoDirfid
	}

	var dirs []*ninep.Dir
	for num == 0 || len(dirs) < num {
		ents, err := clnt.Readdir(file.fid, file.offset, file.fid.Iounit)
		if err != nil {
			return dirs, err
		}
		if len(ents) == 0 {
			return dirs, io.EOF
		}

		for _, e := range ents {
			if num != 0 && len(dirs) == num {
				break
			}
			if e.Name != "." && e.Name != ".." {
				d, err := file.entryDir(e.Name)
				switch nerr, _ := err.(*ninep.Error); {
				case err == nil:
					dirs = append(dirs, d)
				case nerr == nil || nerr.Errornum != ninep.ENOENT:
					return dirs, err
				}
			}
			file.offset = e.Offset
		}
	}
	return dirs, nil
}

// entryDir returns the stat of the file name in the directory of the
// File, as FStat makes it on 9P2000.L.
func (file *File) entryDir(name string) (*ninep.Dir, error) {
	clnt := file.fid.Clnt
	fid := clnt.FidAlloc()
	defer clnt.Clunk(fid)
	if _, err := clnt.Walk(file.dirfid, fid, []string{name}); err != nil {
		return nil, err
	}
	return clnt.attrDir(fid, name)
}

// Reads the entries of the directory associated with the File, "." and
// ".." among them, without their attributes. Returns at most num entries
// (if num is 0, all of them), and io.EOF with the last of them, or an
// Error. It needs 9P2000.L.
func (file *File) Dirents(num int) ([]ninep.Dirent, error) {
	clnt := file.fid.Clnt
	if !clnt.Dotl {
		return nil, errNotDotl
	}

	var all []ninep.Dirent
	for num == 0 || len(all) < num {
		ents, err := clnt.Readdir(file.fid, file.offset, file.fid.Iounit)
		if err != nil {
			return all, err
		}
		if len(ents) == 0 {
			return all, io.EOF
		}

		if num != 0 && len(all)+len(ents) > num {
			ents = ents[:num-len(all)]
		}
		all = append(all, ents...)
		file.offset = ents[len(ents)-1].Offset
	}
	return all, nil
}
