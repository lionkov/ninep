# Known bugs

Defects known in ninep and not yet fixed. Remove an entry in the commit
that fixes it.

## Protocol (package ninep)

### A string longer than 65535 bytes makes a corrupt message

`pstr` writes the string's length as `uint16(len(s))` and then copies
every byte, and the Pack functions size the message for every byte. A
longer string gets a length prefix that disagrees with its contents, and
the receiver misreads the rest of the message. The Pack functions should
refuse such a string.

### Errnos are mistranslated on Windows

`LinuxErrno` and `HostErrno` take 1 through 34, except 11, to be the
same errno on every system but Linux and Darwin. That holds for the Unix
systems, but a Windows `syscall.Errno` is a Windows error code, whose
numbers mean other things.

## Server (package srv)

### Tversion does not free the connection's fids

A Tversion starts a new session: the protocol requires the server to
abort the requests in progress and free every fid. `Srv.version` marks
the requests flushed but leaves `Conn.Fidpool` as it was, so the old
session's fids stay valid in the new one.

### Every connection allocates eight times the server's msize

`Conn.recv` allocates a buffer of `8 * Msize` before the client has
negotiated anything; at the default msize that is 8 MiB per connection,
whatever msize the client then asks for. A client can hold that much
server memory per connection it opens, and short connections are slow:
`TestAttach` in `clnt`, which mounts 1024 times, takes about 80 seconds.
`Clnt.recv` sizes its buffer the same way.

## Unix file server (srv/ufs)

### Symlinks lead out of the tree

ufs resolves paths with the host's system calls, which follow symlinks:
a symlink in the tree whose target lies outside it gives clients the
target. Attach names, walks and renames cannot climb above the attached
tree, but containing symlinks needs `os.Root`, whose `Rename`,
`Symlink`, `Link`, `Readlink` and `Chmod` arrived in Go 1.25.

### Every client acts with the server's identity

ufs performs every operation as the server process, whatever user
attached. Files a client creates belong to the server's user, and the
host's permission checks are the server's, not the client's. The mapped
model records the owner and mode a client gives a file, but nothing
checks a client's requests against them: every client can do what the
server can.

### A fid names a path, not a file

A ufs fid holds its file's path. A rename moves the paths of the fids it
affects, but a fid of a file that is removed, or replaced by a rename
onto its name, names whatever later takes that name, or nothing. Only an
open fid keeps its file, through its descriptor, and only for the
requests that use the descriptor: reads, writes, Tstat, Tgetattr,
Txattrwalk, and the changes of Twstat and Tsetattr other than a rename.

## Client (package clnt)

### The Tag API is broken

Every request a `Tag` sends carries the tag's one tag, so it cannot have
two requests outstanding, which is what it is for. In `Tag.reqproc` the
`Topen` and `Tclunk` cases have empty bodies (Go cases do not fall
through), so an Ropen leaves the fid's qid and iounit unset and a clunk
never returns the fid to the pool; and when the connection fails the
request has no reply, which `reqproc` dereferences.

## Tests and tooling

### go vet fails

`go vet ./...` reports `ninep.Error` literals with unkeyed fields
throughout the code, and `Fatalf` called from goroutines other than the
test's in `clnt/clnt_test.go`; such a failure does not stop the test.
