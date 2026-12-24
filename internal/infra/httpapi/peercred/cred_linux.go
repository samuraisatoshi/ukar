//go:build linux

package peercred

import "golang.org/x/sys/unix"

// credFromFD reads SO_PEERCRED from a connected Unix-socket fd (Linux), yielding
// the peer process's UID and PID as reported by the kernel.
func credFromFD(fd uintptr) PeerCred {
	ucred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return PeerCred{}
	}
	return PeerCred{UID: int(ucred.Uid), PID: int(ucred.Pid), OK: true}
}
