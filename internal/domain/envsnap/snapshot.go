package envsnap

import (
	"regexp"
	"time"
)

// SnapshotHash is the content-addressed SHA-256 hash of an entry set.
// It identifies a unique snapshot payload regardless of when it was created.
type SnapshotHash string

var snapshotHashRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Validate checks that h is a 64-character lowercase hex string.
func (h SnapshotHash) Validate() error {
	if !snapshotHashRE.MatchString(string(h)) {
		return ErrInvalidSnapshotHash
	}
	return nil
}

// EnvSnapshot is an immutable, append-only versioned snapshot of an env var set.
// All fields are unexported. No setters exist — mutability is enforced at compile time.
// The domain never computes the hash; it receives it from the Hasher port.
type EnvSnapshot struct {
	hash        SnapshotHash
	envConfigID EnvConfigID
	seq         int64      // server-assigned BIGSERIAL; 0 until persisted
	entries     []EnvEntry // defensive copy on construction and all reads
	createdAt   time.Time
}

// NewEnvSnapshot constructs a validated, immutable EnvSnapshot.
// hash must be pre-computed by the infra Hasher. entries are defensively copied.
// seq is left at 0 — it is assigned by Postgres BIGSERIAL after Append.
func NewEnvSnapshot(hash SnapshotHash, configID EnvConfigID, entries []EnvEntry, clock Clock) (EnvSnapshot, error) {
	if err := hash.Validate(); err != nil {
		return EnvSnapshot{}, err
	}
	if configID == "" {
		return EnvSnapshot{}, ErrConfigIDRequired
	}
	if err := validateEntries(entries); err != nil {
		return EnvSnapshot{}, err
	}
	return EnvSnapshot{
		hash:        hash,
		envConfigID: configID,
		seq:         0,
		entries:     copyEntries(entries),
		createdAt:   clock.Now(),
	}, nil
}

// RehydrateEnvSnapshot reconstructs a snapshot from persisted state.
// No validation — trusts the persistence layer.
func RehydrateEnvSnapshot(hash SnapshotHash, configID EnvConfigID, seq int64, entries []EnvEntry, createdAt time.Time) EnvSnapshot {
	return EnvSnapshot{
		hash:        hash,
		envConfigID: configID,
		seq:         seq,
		entries:     copyEntries(entries),
		createdAt:   createdAt,
	}
}

func (s EnvSnapshot) Hash() SnapshotHash    { return s.hash }
func (s EnvSnapshot) EnvConfigID() EnvConfigID { return s.envConfigID }
func (s EnvSnapshot) Seq() int64             { return s.seq }
func (s EnvSnapshot) EntryCount() int        { return len(s.entries) }
func (s EnvSnapshot) CreatedAt() time.Time   { return s.createdAt }

// Entries returns a defensive copy of the entry slice — callers cannot mutate internal state.
func (s EnvSnapshot) Entries() []EnvEntry {
	return copyEntries(s.entries)
}
