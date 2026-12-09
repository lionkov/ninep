#!/bin/bash
# Copyright 2026 The Ninep Authors.  All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# kernel-smoke.sh mounts ninep's example servers with the Linux kernel's
# 9P2000.L client (v9fs) and checks that ordinary file operations behave
# on the mounts as they do on a local filesystem. It serves ufs under the
# mapped model and under passthrough, each mounted twice so that locks
# are tested between two clients, and ramfs, a tree of srv.Fsrv files.
#
# It needs root, for mount; the kernel's 9p and 9pnet_tcp modules; Go;
# python3; and GNU coreutils. Run it from anywhere in the repository:
#
#	sudo scripts/kernel-smoke.sh
#
# It looks for go on PATH and in ~/.local/go/bin, the home being that of
# the user who ran sudo, and /usr/local/go/bin; set GO to use another.
#
# Under sudo it builds the servers as the user who ran sudo, with that
# user's Go caches, and makes one file as that user through the mount.
#
# Options:
#	-c MODE	mount with cache=MODE (default: the kernel's, no caching)
#	-d DIR	make the work directory in DIR (default /var/tmp); its
#		filesystem must support user extended attributes, which the
#		mapped model keeps owners and modes in
#	-k	keep the work directory, with the report and the servers'
#		logs; it is kept anyway if a check fails
#	-l	local: run the checks on a directory of the host instead of
#		a mount, to test the checks themselves; needs no root
#	-m SIZE	mount with msize=SIZE (default 65536, small enough that a
#		large directory takes several Treaddirs)
#	-v	run the servers with -d 1, which logs every 9P message
#
# It prints a line for each check, which it writes to the file report in
# the work directory as well, and exits with the number of checks that
# failed (at most 125), or 126 if it cannot set up.

set -u
export LC_ALL=C

cache= base=/var/tmp keep= local= msize=65536 verbose=0
while getopts c:d:klm:v opt; do
	case $opt in
	c) cache=$OPTARG ;;
	d) base=$OPTARG ;;
	k) keep=1 ;;
	l) local=1 ;;
	m) msize=$OPTARG ;;
	v) verbose=1 ;;
	*) sed -n 's/^#\t//p' "$0" >&2; exit 126 ;;
	esac
done

repo=$(cd "$(dirname "$0")/.." && pwd)
home=$HOME
[ -n "${SUDO_USER:-}" ] && home=$(getent passwd "$SUDO_USER" | cut -d: -f6)
if [ -z "${GO:-}" ]; then
	for GO in "$(command -v go)" "$home/.local/go/bin/go" /usr/local/go/bin/go ""; do
		[ -x "$GO" ] && break
	done
fi
root=
[ "$(id -u)" = 0 ] && root=1

passes=0 fails=0 skips=0
pass() { passes=$((passes + 1)); printf 'ok    %s\n' "$1"; }
skip() { skips=$((skips + 1)); printf 'skip  %s\n' "$1"; }
fail() {
	fails=$((fails + 1))
	printf 'FAIL  %s\n' "$1"
	[ -n "${2:-}" ] && printf '%s\n' "$2" | tail -n 20 | sed 's/^/      /'
	return 0
}
die() { printf 'kernel-smoke: %s\n' "$*" >&2; exit 126; }

command -v python3 >/dev/null || die "needs python3"
[ -n "$GO" ] || die "cannot find go on PATH, in $home/.local/go/bin or in /usr/local/go/bin: set GO to its path"
[ -n "$local" ] || [ -n "$root" ] || die "needs root to mount (or -l to test the checks locally)"

work=$(mktemp -d "$base/ninep-smoke.XXXXXX") || die "cannot make a work directory in $base"
chmod 755 "$work"
exec > >(tee "$work/report") 2>&1

pids=() mounts=()

# finish unmounts what is mounted and stops the servers.
finish() {
	local m p
	for m in ${mounts[@]+"${mounts[@]}"}; do
		umount "$m" 2>/dev/null || umount -l "$m"
	done
	mounts=()
	for p in ${pids[@]+"${pids[@]}"}; do
		kill "$p" 2>/dev/null
		wait "$p" 2>/dev/null
	done
	pids=()
}

cleanup() {
	finish
	if [ -n "$keep" ] || [ "$fails" -gt 0 ]; then
		echo "work directory kept: $work"
	else
		rm -rf "$work"
	fi
}
trap cleanup EXIT
trap 'exit 126' INT TERM

# build builds the example servers into $work/bin.
build() {
	local as=()
	mkdir "$work/bin"
	if [ -n "$root" ] && [ -n "${SUDO_USER:-}" ]; then
		chown "$SUDO_USER" "$work/bin"
		as=(sudo -u "$SUDO_USER" -H)
	fi
	(cd "$repo" && ${as[@]+"${as[@]}"} "$GO" build -o "$work/bin/" ./srv/examples/ufs ./srv/examples/ramfs) ||
		die "cannot build the servers"
}

# serve LABEL SERVER ARGS... starts SERVER with ARGS on a free port, which
# it leaves in $port, and waits until it takes connections. Its output
# goes to $work/LABEL.log.
serve() {
	local label=$1 server=$2
	shift 2
	port=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
	"$work/bin/$server" -addr "127.0.0.1:$port" -d "$verbose" "$@" >"$work/$label.log" 2>&1 &
	pids+=($!)
	for _ in $(seq 50); do
		(exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null && return 0
		kill -0 "${pids[-1]}" 2>/dev/null || break
		sleep 0.1
	done
	die "$server did not start; see $work/$label.log"
}

# mount9p DIR mounts the server on $port at DIR, which it makes.
mount9p() {
	local opts="trans=tcp,port=$port,version=9p2000.L,msize=$msize${cache:+,cache=$cache}"
	mkdir -p "$1"
	mount -t 9p -o "$opts" 127.0.0.1 "$1" || die "mount -t 9p -o $opts failed"
	mounts+=("$1")
}

# The checks run in $MNT. A shell check fails if its script does; it may
# call "fails CMD..." for a command that must fail.
prelude='fails() { if "$@" 2>/dev/null; then echo "succeeded: $*" >&2; return 1; fi; }
'

# check NAME SCRIPT runs SCRIPT with bash -e in $MNT.
check() {
	local out
	if out=$(cd "$MNT" && bash -e -x -o pipefail -c "$prelude$2" 2>&1); then
		pass "$1"
	else
		fail "$1" "$out"
	fi
}

# rootcheck NAME SCRIPT is check, for root.
rootcheck() {
	if [ -n "$root" ]; then check "$@"; else skip "$1 (needs root)"; fi
}

# pycheck NAME runs the python on its input in $MNT, without the site
# module, whose hooks (Ubuntu's apport among them) would clutter a
# failure's traceback.
pycheck() {
	local out
	if out=$(cd "$MNT" && python3 -S - 2>&1); then pass "$1"; else fail "$1" "$out"; fi
}

# hostcheck NAME SCRIPT and hostpy NAME are check and pycheck in the
# exported tree, as the host sees it.
hostcheck() { MNT=$EXPORT check "host: $1" "$2"; }
hostpy() { MNT=$EXPORT pycheck "host: $1"; }

# posix_checks checks what a filesystem served by ufs, like a local one,
# does.
posix_checks() {
	check "write and read a file" 'printf hello >rw; test "$(cat rw)" = hello'
	check "append" 'printf a >ap; printf b >>ap; test "$(cat ap)" = ab'
	check "truncate" 'printf 0123456789 >tr; truncate -s 4 tr; test "$(cat tr)" = 0123'
	check "copy 8 MiB and compare" 'head -c 8388608 /dev/urandom >"$WORK/big"; cp "$WORK/big" big; cmp big "$WORK/big"'
	check "make and remove directories" 'mkdir -p md/a/b; test -d md/a/b; rmdir md/a/b md/a md; test ! -e md'
	check "rmdir of a full directory fails" 'mkdir full; : >full/f; fails rmdir full; rm full/f; rmdir full'
	check "list a directory" 'mkdir ls; : >ls/x; mkdir ls/y; test "$(ls -a ls | tr "\n" " ")" = ". .. x y "'
	check "find" 'mkdir -p fd/x/y; : >fd/x/y/z; test "$(find fd | sort | tr "\n" " ")" = "fd fd/x fd/x/y fd/x/y/z "'
	check "rename in a directory" 'printf r >mv1; mv mv1 mv2; test ! -e mv1; test "$(cat mv2)" = r'
	check "rename over a file" 'printf new >ro1; printf old >ro2; mv -f ro1 ro2; test "$(cat ro2)" = new; test ! -e ro1'
	check "rename a directory" 'mkdir -p rd1/sub; printf x >rd1/sub/f; mv rd1 rd2; test "$(cat rd2/sub/f)" = x; test ! -e rd1'
	check "hard link" 'printf h >hl; ln hl hl2; test "$(stat -c %h hl)" = 2; test "$(cat hl2)" = h; rm hl2; test "$(stat -c %h hl)" = 1'
	check "symlink" 'printf s >st; ln -s st sl; test -L sl; test "$(readlink sl)" = st; test "$(cat sl)" = s'
	check "chmod" ': >cm; chmod 640 cm; test "$(stat -c %a cm)" = 640; chmod 4755 cm; test "$(stat -c %a cm)" = 4755'
	rootcheck "chown" ': >co; chown 1234:5678 co; test "$(stat -c %u:%g co)" = 1234:5678'
	check "set times" ': >tm; touch -m -d "2001-02-03 04:05:06 UTC" tm; touch -a -d "2002-01-01 UTC" tm
		test "$(stat -c %Y:%X tm)" = "$(date -d "2001-02-03 04:05:06 UTC" +%s):$(date -d "2002-01-01 UTC" +%s)"'
	check "touch sets the present" ': >tn; touch -d "2001-01-01 UTC" tn; touch tn
		d=$(( $(date +%s) - $(stat -c %Y tn) )); test "${d#-}" -le 5'
	check "named pipe" 'mkfifo ff; test -p ff'
	rootcheck "device node" 'mknod dv c 1 3; test -c dv; test "$(stat -c %t:%T dv)" = 1:3'
	check "remove" ': >rm1; rm rm1; test ! -e rm1'
	check "statfs" 'test "$(stat -f -c %b .)" -gt 0'

	pycheck "a removed open file is still read, written and stated" <<'EOF'
import os
fd = os.open("ul", os.O_CREAT | os.O_RDWR, 0o644)
os.unlink("ul")
os.write(fd, b"still here")
st = os.fstat(fd)
assert st.st_size == 10 and st.st_nlink == 0, st
os.ftruncate(fd, 5)
assert os.pread(fd, 100, 0) == b"still"
os.fchmod(fd, 0o600)
assert os.fstat(fd).st_mode & 0o7777 == 0o600, oct(os.fstat(fd).st_mode)
os.close(fd)
EOF

	pycheck "an open file follows its directory's rename" <<'EOF'
import os
os.makedirs("od/sub")
with open("od/sub/f", "w") as f:
    f.write("x")
fd = os.open("od/sub/f", os.O_RDONLY)
os.rename("od", "od2")
assert os.fstat(fd).st_size == 1
assert os.pread(fd, 10, 0) == b"x"
os.close(fd)
with open("od2/sub/f") as f:
    assert f.read() == "x"
EOF

	pycheck "a rename to another directory keeps the file" <<'EOF'
import os
os.mkdir("xa")
os.mkdir("xb")
open("xa/f", "w").close()
ino = os.stat("xa/f").st_ino
os.rename("xa/f", "xb/f")
assert os.stat("xb/f").st_ino == ino
EOF

	pycheck "O_APPEND writes go to the end" <<'EOF'
import os
a = os.open("app", os.O_CREAT | os.O_WRONLY | os.O_APPEND, 0o644)
b = os.open("app", os.O_WRONLY | os.O_APPEND)
os.write(a, b"1")
os.write(b, b"2")
os.write(a, b"3")
os.close(a)
os.close(b)
with open("app", "rb") as f:
    data = f.read()
assert data == b"123", data
EOF

	pycheck "fsync and fdatasync" <<'EOF'
import os
fd = os.open("fs", os.O_CREAT | os.O_WRONLY, 0o644)
os.write(fd, b"x")
os.fsync(fd)
os.fdatasync(fd)
os.close(fd)
d = os.open(".", os.O_RDONLY)
os.fsync(d)
os.close(d)
EOF

	pycheck "extended attributes" <<'EOF'
import errno, os
open("xt", "w").close()
os.setxattr("xt", "user.test", b"value")
assert os.getxattr("xt", "user.test") == b"value"
names = os.listxattr("xt")
assert "user.test" in names, names
assert not [n for n in names if n.startswith("user.virtfs.")], names
os.removexattr("xt", "user.test")
try:
    os.getxattr("xt", "user.test")
    raise AssertionError("the removed attribute is still there")
except OSError as e:
    assert e.errno == errno.ENODATA, e
if os.environ["MODEL"] == "mapped":
    for name, call in (("get", lambda: os.getxattr("xt", "user.virtfs.uid")),
                       ("set", lambda: os.setxattr("xt", "user.virtfs.uid", b"\0\0\0\0"))):
        try:
            call()
            raise AssertionError("a client could %s user.virtfs.uid" % name)
        except OSError as e:
            assert e.errno in (errno.ENODATA, errno.EACCES), e
EOF

	pycheck "a directory of 3000 files" <<'EOF'
import os
os.mkdir("many")
for i in range(3000):
    os.close(os.open("many/%d" % i, os.O_CREAT | os.O_WRONLY, 0o644))
names = os.listdir("many")
assert len(names) == 3000 and len(set(names)) == 3000, len(names)
with os.scandir("many") as entries:
    files = sum(1 for e in entries if e.is_file(follow_symlinks=False))
assert files == 3000, files
EOF

	pycheck "locks keep two clients apart" <<'EOF'
import fcntl, os, subprocess, sys
probe = """
import fcntl, os, sys
fd = os.open(sys.argv[1], os.O_RDWR)
try:
    fcntl.lockf(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
except OSError:
    sys.exit(1)
"""
other = os.path.join(os.environ["MNT2"], "lk")
fd = os.open("lk", os.O_CREAT | os.O_RDWR, 0o644)
fcntl.lockf(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
r = subprocess.run([sys.executable, "-c", probe, other])
assert r.returncode == 1, "the other client took a lock this one holds"
fcntl.lockf(fd, fcntl.LOCK_UN)
r = subprocess.run([sys.executable, "-c", probe, other])
assert r.returncode == 0, "the other client could not take the released lock"
os.close(fd)
EOF

	pycheck "statvfs" <<'EOF'
import os
st = os.statvfs(".")
assert st.f_bsize > 0 and st.f_namemax > 0, st
EOF
}

# host_checks checks, in the exported tree, what posix_checks made there:
# under the mapped model the client's modes, owners and kinds of file are
# attributes of the server's files; under passthrough they are the host's.
host_checks() {
	if [ "$MODEL" = mapped ]; then
		hostcheck "files are the server's, 0600 and 0700" 'test "$(stat -c %a rw)" = 600; test "$(stat -c %a rd2)" = 700'
		hostpy "modes, owners and kinds of file are attributes" <<'EOF'
import os, stat
def attr(path, name, size):
    v = os.getxattr(path, "user.virtfs." + name, follow_symlinks=False)
    assert len(v) == size, (path, name, v)
    return int.from_bytes(v, "little")
assert attr("cm", "mode", 4) == stat.S_IFREG | 0o4755, oct(attr("cm", "mode", 4))
for name, kind in (("sl", stat.S_IFLNK), ("ff", stat.S_IFIFO)):
    assert stat.S_ISREG(os.lstat(name).st_mode), name
    assert stat.S_IFMT(attr(name, "mode", 4)) == kind, name
with open("sl") as f:
    assert f.read() == "st"
if os.geteuid() == 0:
    assert attr("co", "uid", 4) == 1234 and attr("co", "gid", 4) == 5678
    assert os.stat("co").st_uid == 0
    assert stat.S_ISREG(os.lstat("dv").st_mode)
    assert stat.S_IFMT(attr("dv", "mode", 4)) == stat.S_IFCHR
    assert attr("dv", "rdev", 8) == os.makedev(1, 3)
EOF
	else
		hostpy "modes, owners and kinds of file are the host's" <<'EOF'
import os, stat
mnt = os.environ["MNT"]
for name in ("rw", "cm", "rd2"):
    assert os.lstat(name).st_mode == os.lstat(os.path.join(mnt, name)).st_mode, name
assert stat.S_IMODE(os.lstat("cm").st_mode) == 0o4755
assert os.readlink("sl") == "st"
assert stat.S_ISFIFO(os.lstat("ff").st_mode)
if os.geteuid() == 0:
    st = os.lstat("co")
    assert (st.st_uid, st.st_gid) == (1234, 5678), st
    st = os.lstat("dv")
    assert stat.S_ISCHR(st.st_mode) and st.st_rdev == os.makedev(1, 3), st
EOF
	fi
}

# user_check makes a file as the user who ran sudo. Under the mapped model
# it is the user's; under passthrough the server's, which every client
# acts as (BUGS.md).
user_check() {
	local user=${SUDO_USER:-} want what
	if [ -z "$user" ] || [ "$user" = root ]; then
		skip "a file another user makes (run under sudo)"
		return
	fi
	want=$(id -u "$user") what="the user's"
	if [ "$MODEL" = passthrough ]; then
		want=0 what="the server's"
	fi
	check "a file $user makes is $what" \
		"sudo -u '$user' sh -c 'printf u >\"\$1\"' sh \"\$MNT/byuser\"; test \"\$(stat -c %u byuser)\" = $want"
}

# run_ufs MODEL serves a fresh tree with ufs under MODEL, mapped or
# passthrough, mounts it twice, and checks it.
run_ufs() {
	local args=()
	echo "== ufs, $1 model"
	export MODEL=$1 WORK=$work EXPORT=$work/ufs-$1
	mkdir -m 777 "$EXPORT"
	if [ "$MODEL" = mapped ]; then
		python3 -c 'import os, sys; os.setxattr(sys.argv[1], "user.ninep-smoke", b"1"); os.removexattr(sys.argv[1], "user.ninep-smoke")' "$EXPORT" 2>/dev/null ||
			die "$base has no user extended attributes, which the mapped model needs: use -d"
	else
		args=(-passthrough)
	fi

	serve "ufs-$MODEL" ufs -root "$EXPORT" ${args[@]+"${args[@]}"}
	export MNT=$work/mnt-$MODEL MNT2=$work/mnt2-$MODEL
	mount9p "$MNT"
	mount9p "$MNT2"
	posix_checks
	host_checks
	user_check
	finish
}

# run_ramfs serves ramfs, mounts it, and checks it: a file tree has no
# symlinks, special files, locks or extended attributes, and a rename
# stays in its directory and does not replace a file.
run_ramfs() {
	echo "== ramfs (srv.Fsrv)"
	serve ramfs ramfs
	export MNT=$work/mnt-ramfs
	mount9p "$MNT"

	check "write and read a file" 'printf hello >rw; test "$(cat rw)" = hello'
	check "append" 'printf a >ap; printf b >>ap; test "$(cat ap)" = ab'
	check "truncate" 'printf 0123456789 >tr; truncate -s 4 tr; test "$(cat tr)" = 0123'
	check "copy 1 MiB and compare" 'head -c 1048576 /dev/urandom >"$WORK/rbig"; cp "$WORK/rbig" big; cmp big "$WORK/rbig"'
	check "make and remove directories" 'mkdir -p md/a/b; test -d md/a/b; rmdir md/a/b md/a md; test ! -e md'
	check "rmdir of a full directory fails" 'mkdir full; : >full/f; fails rmdir full; rm full/f; rmdir full'
	check "list a directory" 'mkdir ls; : >ls/x; mkdir ls/y; test "$(ls -a ls | tr "\n" " ")" = ". .. x y "'
	check "rename in a directory" 'printf r >mv1; mv mv1 mv2; test ! -e mv1; test "$(cat mv2)" = r'
	check "chmod" ': >cm; chmod 600 cm; test "$(stat -c %a cm)" = 600'
	check "set mtime" ': >tm; touch -m -d "2001-02-03 04:05:06 UTC" tm
		test "$(stat -c %Y tm)" = "$(date -d "2001-02-03 04:05:06 UTC" +%s)"'
	check "remove" ': >rm1; rm rm1; test ! -e rm1'
	check "statfs says v9fs" 'test "$(stat -f -c %t .)" = 1021997'

	pycheck "what a file tree lacks it refuses" <<'EOF'
import errno, fcntl, os
os.mkdir("xa")
os.mkdir("xb")
open("xa/f", "w").close()
open("xa/g", "w").close()
def refused(what, call, err):
    try:
        call()
    except OSError as e:
        assert e.errno == err, (what, e)
        return
    raise AssertionError(what + " was not refused")
refused("a symlink", lambda: os.symlink("f", "xa/sl"), errno.EPERM)
refused("a named pipe", lambda: os.mkfifo("xa/ff"), errno.EPERM)
refused("a rename to another directory", lambda: os.rename("xa/f", "xb/f"), errno.EXDEV)
refused("a rename over a file", lambda: os.rename("xa/f", "xa/g"), errno.EEXIST)
refused("setxattr", lambda: os.setxattr("xa/f", "user.x", b"1"), errno.EOPNOTSUPP)
fd = os.open("xa/f", os.O_RDWR)
refused("a lock", lambda: fcntl.lockf(fd, fcntl.LOCK_EX | fcntl.LOCK_NB), errno.ENOLCK)
os.fsync(fd)
os.close(fd)
EOF
	finish
}

# run_local runs posix_checks on a directory of the host, which the
# checks must pass as a local filesystem does, and starts and stops the
# servers without mounting them.
run_local() {
	echo "== local directory"
	export MODEL=local WORK=$work MNT=$work/local MNT2=$work/local EXPORT=$work/local
	mkdir "$MNT"
	posix_checks

	echo "== servers"
	mkdir "$work/tree"
	serve ufs ufs -root "$work/tree"
	pass "ufs starts"
	serve ramfs ramfs
	pass "ramfs starts"
	finish
}

build
if [ -n "$local" ]; then
	run_local
else
	modprobe -q 9pnet_tcp 2>/dev/null
	run_ufs mapped
	run_ufs passthrough
	run_ramfs
fi

printf '%d passed, %d failed, %d skipped\n' "$passes" "$fails" "$skips"
exit $((fails > 125 ? 125 : fails))
