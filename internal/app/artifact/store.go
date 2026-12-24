package artifact

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

// Kind is the reference kind served by the store.
const Kind = "art"

const (
	defaultTTL          = 24 * time.Hour
	defaultMaxBytes     = 200 << 20
	defaultShare        = 50 << 20
	defaultMaxItemBytes = 8 << 20
	defaultSweep        = time.Minute
	defaultOrphanGrace  = time.Hour
	defaultCacheEntries = 8
	defaultCacheBytes   = 32 << 20
)

var (
	// ErrTooLarge is returned by Put for a payload above the per-item cap.
	ErrTooLarge = errors.New("payload too large: max 8 MB; store less or split it")
	// ErrNoSession is returned by Put with no session unless the scope is WorkspaceOnly.
	ErrNoSession = errors.New("artifact: put needs a session id, or WorkspaceOnly for a workspace-wide ref")
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Options tunes the store; zero values take the contract defaults.
type Options struct {
	TTL            time.Duration
	MaxBytes       int64
	WorkspaceShare int64
	MaxItemBytes   int64
	SweepEvery     time.Duration
	OrphanGrace    time.Duration
	CacheEntries   int
	CacheBytes     int64
	Clock          func() time.Time
	NewID          func() (string, error)
	Logger         *slog.Logger
}

func (o *Options) defaults() {
	setDur := func(v *time.Duration, d time.Duration) {
		if *v <= 0 {
			*v = d
		}
	}
	setInt := func(v *int64, d int64) {
		if *v <= 0 {
			*v = d
		}
	}
	setDur(&o.TTL, defaultTTL)
	setDur(&o.SweepEvery, defaultSweep)
	setDur(&o.OrphanGrace, defaultOrphanGrace)
	setInt(&o.MaxBytes, defaultMaxBytes)
	setInt(&o.WorkspaceShare, defaultShare)
	setInt(&o.MaxItemBytes, defaultMaxItemBytes)
	setInt(&o.CacheBytes, defaultCacheBytes)
	if o.CacheEntries <= 0 {
		o.CacheEntries = defaultCacheEntries
	}
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.NewID == nil {
		o.NewID = randomID
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
}

// Store is the artifact service and the resolver of kind "art".
// The lock guards only the index; payload reads, hashing and splitting run outside it.
type Store struct {
	blobs        BlobStore
	opt          Options
	cache        *lineCache
	mu           sync.Mutex
	index        map[string]Meta
	used         int64
	usedByWS     map[string]int64
	orphanBytes  int64
	pending      map[string]int64
	pendingBytes int64
	lastSweep    time.Time
	lastSeq      int64
	unavailable  error
}

// NewStore wires the policy over a BlobStore and loads the index and the orphan total once.
func NewStore(blobs BlobStore, opt Options) (*Store, error) {
	opt.defaults()
	s := &Store{blobs: blobs, opt: opt, cache: newLineCache(opt.CacheEntries, opt.CacheBytes),
		index: map[string]Meta{}, usedByWS: map[string]int64{}, pending: map[string]int64{}}
	metas, err := blobs.List()
	if err != nil {
		return nil, fmt.Errorf("artifact: load index: %w", err)
	}
	for _, m := range metas {
		s.addIndexLocked(m)
		if m.Seq > s.lastSeq {
			s.lastSeq = m.Seq
		}
	}
	orphans, err := blobs.Orphans()
	if err != nil {
		return nil, fmt.Errorf("artifact: load orphans: %w", err)
	}
	for _, o := range orphans {
		s.orphanBytes += o.Size
	}
	return s, nil
}

// Unavailable returns a non-nil Store whose every Put, Read and Sweep fails with ref.ErrUnavailable.
func Unavailable(openErr error) *Store {
	return &Store{unavailable: fmt.Errorf("%w: %w", ref.ErrUnavailable, openErr)}
}

func randomID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("artifact: random id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Kind returns "art".
func (s *Store) Kind() string { return Kind }

// Put stores text once and returns ref:art:<id>; kind is a metadata label only.
func (s *Store) Put(ctx context.Context, scope ref.Scope, kind string, text string) (string, error) {
	if s.unavailable != nil {
		return "", s.unavailable
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("artifact: put: %w", err)
	}
	if scope.WorkspaceID == "" {
		return "", errors.New("artifact: put: workspace id is required")
	}
	if scope.SessionID == "" && !scope.WorkspaceOnly {
		return "", ErrNoSession
	}
	size := int64(len(text))
	if size > s.opt.MaxItemBytes {
		return "", fmt.Errorf("%w (got %d bytes)", ErrTooLarge, size)
	}
	if size > s.opt.MaxBytes {
		return "", fmt.Errorf("artifact: put: payload of %d bytes exceeds the store limit of %d", size, s.opt.MaxBytes)
	}
	sum := sha256.Sum256([]byte(text))
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opt.Clock()
	if now.Sub(s.lastSweep) >= s.opt.SweepEvery {
		s.expireLocked(now)
		s.lastSweep = now
	}
	if err := s.makeRoomLocked(scope.WorkspaceID, size); err != nil {
		return "", err
	}
	id, err := s.opt.NewID()
	if err != nil {
		return "", err
	}
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("artifact: put: generated id %q is not 16 hex chars", id)
	}
	if _, dup := s.index[id]; dup {
		return "", fmt.Errorf("artifact: put: generated id %s already exists", id)
	}
	meta := Meta{ID: id, Kind: kind, WorkspaceID: scope.WorkspaceID, SessionID: scope.SessionID,
		Created: now, Seq: s.nextSeqLocked(now), Size: size, SHA256: hex.EncodeToString(sum[:])}
	if err := s.blobs.Write(meta, text); err != nil {
		return "", fmt.Errorf("artifact: put %s: %w", id, err)
	}
	s.addIndexLocked(meta)
	return ref.Format(Kind, id), nil
}

func (s *Store) nextSeqLocked(now time.Time) int64 {
	seq := now.UnixNano()
	if seq <= s.lastSeq {
		seq = s.lastSeq + 1
	}
	s.lastSeq = seq
	return seq
}

func (s *Store) expired(m Meta, now time.Time) bool {
	return !now.Before(m.Created.Add(s.opt.TTL))
}

// Read pages a stored payload after the expiry and access checks.
func (s *Store) Read(ctx context.Context, scope ref.Scope, id string, offset, limit int) (ref.Chunk, error) {
	if s.unavailable != nil {
		return ref.Chunk{}, s.unavailable
	}
	if err := ctx.Err(); err != nil {
		return ref.Chunk{}, fmt.Errorf("artifact: read: %w", err)
	}
	if !idPattern.MatchString(id) {
		return ref.Chunk{}, fmt.Errorf("%w: artifact id must be 16 hex chars", ref.ErrBadRef)
	}
	m, err := s.checkAccess(scope, id)
	if err != nil {
		return ref.Chunk{}, err
	}
	lines, err := s.loadLines(m)
	if err != nil {
		return ref.Chunk{}, err
	}
	return ref.PageSplit(lines, offset, limit)
}

// checkAccess reads the metadata under the lock: expiry, then workspace and session.
func (s *Store) checkAccess(scope ref.Scope, id string) (Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.index[id]
	if !ok {
		return Meta{}, ref.ErrExpired
	}
	if s.expired(m, s.opt.Clock()) {
		s.dropLocked(id)
		return Meta{}, ref.ErrExpired
	}
	if m.WorkspaceID != scope.WorkspaceID || (m.SessionID != "" && m.SessionID != scope.SessionID) {
		return Meta{}, ref.ErrForbidden
	}
	return m, nil
}

// loadLines serves the cached lines or reads, verifies and splits the payload outside the lock.
func (s *Store) loadLines(m Meta) ([]string, error) {
	if lines, ok := s.cache.get(m.ID, m.SHA256); ok {
		return lines, nil
	}
	text, err := s.blobs.ReadText(m.ID)
	if errors.Is(err, ErrBlobNotFound) {
		s.dropIfSame(m, true)
		return nil, ref.ErrExpired
	}
	if err != nil {
		return nil, fmt.Errorf("artifact: read text %s: %w", m.ID, err)
	}
	if int64(len(text)) != m.Size {
		return nil, s.quarantine(m, fmt.Sprintf("size %d does not match the stored size %d", len(text), m.Size))
	}
	if sum := sha256.Sum256([]byte(text)); hex.EncodeToString(sum[:]) != m.SHA256 {
		return nil, s.quarantine(m, "sha256 does not match")
	}
	lines := ref.SplitLines(text)
	s.cache.put(m.ID, m.SHA256, lines, m.Size)
	return lines, nil
}

// dropIfSame removes m from the index if it was not replaced meanwhile; deleteFiles also deletes its files.
func (s *Store) dropIfSame(m Meta, deleteFiles bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.index[m.ID]; !ok || cur.SHA256 != m.SHA256 {
		return
	}
	if deleteFiles {
		s.dropLocked(m.ID)
		return
	}
	s.removeIndexLocked(m.ID)
}

// quarantine moves a payload that failed verification aside and returns an error with context.
func (s *Store) quarantine(m Meta, reason string) error {
	s.dropIfSame(m, false)
	if err := s.blobs.Quarantine(m.ID, reason); err != nil {
		return fmt.Errorf("artifact: %s failed verification (%s); quarantine failed: %w", m.ID, reason, err)
	}
	return fmt.Errorf("artifact: %s failed verification (%s) and was quarantined", m.ID, reason)
}
