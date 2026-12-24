//go:build !linux && !darwin

package peercred

// credFromFD is a no-op on platforms without Unix peer-credential support (e.g.
// Windows). Bootstrap authorization there must rely on a different anchor
// (EP-123 W4 mTLS); locally it degrades to unauthorized (OK=false).
func credFromFD(fd uintptr) PeerCred {
	return PeerCred{}
}
