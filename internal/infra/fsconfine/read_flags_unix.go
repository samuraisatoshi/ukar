//go:build unix

package fsconfine

import (
	"os"
	"syscall"
)

// openReadFlags adds O_NONBLOCK: a FIFO swapped in after the type check cannot block the open.
const openReadFlags = os.O_RDONLY | syscall.O_NONBLOCK
