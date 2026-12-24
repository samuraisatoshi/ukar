//go:build darwin

package peercred

import "golang.org/x/sys/unix"

// credFromFD reads LOCAL_PEERCRED from a connected Unix-socket fd (macOS) for the
// peer UID, and LOCAL_PEEREPID (best-effort) for the PID. The UID is the anchor;
// a PID of 0 simply means the platform did not report it and is not fatal.
func credFromFD(fd uintptr) PeerCred {
	xucred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return PeerCred{}
	}
	pid, _ := unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEEREPID)
	return PeerCred{UID: int(xucred.Uid), PID: pid, OK: true}
}
