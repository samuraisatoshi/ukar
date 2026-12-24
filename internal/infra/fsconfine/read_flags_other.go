//go:build !unix

package fsconfine

import "os"

// openReadFlags is a plain read-only open where O_NONBLOCK does not exist.
const openReadFlags = os.O_RDONLY
