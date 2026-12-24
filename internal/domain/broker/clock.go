package broker

import "time"

// Clock is the time port — injected so the domain is deterministic in tests.
type Clock interface {
	Now() time.Time
}
