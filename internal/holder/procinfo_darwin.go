package holder

import (
	"bytes"
	"errors"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// processName is the name pid was started as (its argv[0], without the
// folder), as ps shows it: /bin/sh runs bash, but a shell started as sh is
// named sh. When the arguments can't be read it is the executable's name,
// of which the kernel keeps the first 16 bytes.
func processName(pid int) string {
	// kern.procargs2 is argc (4 bytes), the executable's path, NUL padding,
	// then argv.
	if args, err := unix.SysctlRaw("kern.procargs2", pid); err == nil && len(args) > 4 {
		if _, rest, ok := bytes.Cut(args[4:], []byte{0}); ok {
			rest = bytes.TrimLeft(rest, "\x00")
			if argv0, _, ok := bytes.Cut(rest, []byte{0}); ok && len(argv0) > 0 {
				return filepath.Base(string(argv0))
			}
		}
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return ""
	}
	return unix.ByteSliceToString(k.Proc.P_comm[:])
}

// The kernel's proc_info call, as libproc's proc_pidinfo makes it, asking
// for PROC_PIDVNODEPATHINFO: struct proc_vnodepathinfo, whose first member
// is the current folder's vnode_info_path (a 152-byte vnode_info, then a
// MAXPATHLEN path).
const (
	sysProcInfo           = 336
	procInfoCallPIDInfo   = 2
	procPIDVnodePathInfo  = 9
	vnodeInfoSize         = 152
	maxPathLen            = 1024
	procVnodePathInfoSize = 2 * (vnodeInfoSize + maxPathLen)
)

// processCwd is pid's current folder, asked of the kernel directly.
func processCwd(pid int) (string, error) {
	var buf [procVnodePathInfoSize]byte
	n, _, errno := syscall.Syscall6(sysProcInfo, procInfoCallPIDInfo, uintptr(pid), procPIDVnodePathInfo, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if errno != 0 {
		return "", errno
	}
	if n != uintptr(len(buf)) {
		return "", errors.New("proc_info returned a short answer")
	}
	path := buf[vnodeInfoSize : vnodeInfoSize+maxPathLen]
	if i := bytes.IndexByte(path, 0); i >= 0 {
		path = path[:i]
	}
	if len(path) == 0 {
		return "", errors.New("proc_info returned no folder")
	}
	return string(path), nil
}
