// Package secsurfaceinfra holds the adapters of the security surface gate (EP-SECURITY-SURFACE-GATE).
// pack_loader.go — load the check packs of config/security-surface/ (CD-SECSURF-PACK-SCHEMA).
package secsurfaceinfra

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// DefaultPackDir is the pack folder, relative to the ukar-core working directory. The container image copies config/.
const DefaultPackDir = "config/security-surface"

// PackLoader reads each *.yaml file of a folder as one pack. It fails closed: a missing or empty folder,
// a file that is not *.yaml, an unknown key or an invalid check is an error that names the file and the check.
type PackLoader struct {
	fsys       fs.FS
	knownClass func(string) bool
}

// NewPackLoader reads packs from fsys. knownClass is the TBox class test.
func NewPackLoader(fsys fs.FS, knownClass func(string) bool) *PackLoader {
	return &PackLoader{fsys: fsys, knownClass: knownClass}
}

// NewDirPackLoader reads packs from a folder on disk.
func NewDirPackLoader(dir string, knownClass func(string) bool) *PackLoader {
	return NewPackLoader(os.DirFS(dir), knownClass)
}

// Load reads, validates and hashes the packs. The hash covers the sorted file names and their bytes.
func (l *PackLoader) Load() (secsurface.PackSet, error) {
	entries, err := fs.ReadDir(l.fsys, ".")
	if err != nil {
		return secsurface.PackSet{}, fmt.Errorf("%w: read pack folder: %v", secsurface.ErrPackInvalid, err)
	}
	if len(entries) == 0 {
		return secsurface.PackSet{}, fmt.Errorf("%w: the pack folder is empty", secsurface.ErrPackInvalid)
	}
	h := sha256.New()
	var set secsurface.PackSet
	owner := map[string]string{}    // check id -> file
	packFile := map[string]string{} // pack id -> file
	for _, e := range entries {     // fs.ReadDir sorts by name
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".yaml") {
			return secsurface.PackSet{}, fmt.Errorf("%w: file %s: not a *.yaml pack file", secsurface.ErrPackInvalid, name)
		}
		raw, err := fs.ReadFile(l.fsys, name)
		if err != nil {
			return secsurface.PackSet{}, fmt.Errorf("%w: file %s: read: %v", secsurface.ErrPackInvalid, name, err)
		}
		p, err := l.parse(name, raw)
		if err != nil {
			return secsurface.PackSet{}, err
		}
		if prev, dup := packFile[p.ID]; dup {
			return secsurface.PackSet{}, fmt.Errorf("%w: file %s: pack %s: duplicate pack id, also in file %s", secsurface.ErrPackInvalid, name, p.ID, prev)
		}
		packFile[p.ID] = name
		for _, id := range sortedIDs(p.Checks) {
			if prev, dup := owner[id]; dup {
				return secsurface.PackSet{}, fmt.Errorf("%w: file %s: check %s: duplicate check id, also in file %s", secsurface.ErrPackInvalid, name, id, prev)
			}
			owner[id] = name
		}
		fmt.Fprintf(h, "%s:%d:", name, len(raw))
		h.Write(raw)
		set.Packs = append(set.Packs, p)
	}
	set.Hash = hex.EncodeToString(h.Sum(nil))
	return set, nil
}

// rawPack keeps each check as a node, so each check gets its own strict decode and its errors name the check.
type rawPack struct {
	ID                    string           `yaml:"id"`
	Version               string           `yaml:"version"`
	Layer                 secsurface.Layer `yaml:"layer"`
	secsurface.Activation `yaml:",inline"`
	Checks                map[string]yaml.Node `yaml:"checks"`
}

func (l *PackLoader) parse(name string, raw []byte) (secsurface.Pack, error) {
	var rp rawPack
	if err := decodeStrict(raw, &rp); err != nil {
		return secsurface.Pack{}, fmt.Errorf("%w: file %s: check (pack level): decode: %v", secsurface.ErrPackInvalid, name, err)
	}
	p := secsurface.Pack{ID: rp.ID, Version: rp.Version, Layer: rp.Layer, Activation: rp.Activation, Checks: map[string]secsurface.Check{}, File: name}
	for _, id := range sortedIDs(rp.Checks) {
		node := rp.Checks[id]
		b, err := yaml.Marshal(&node) // node.Decode would not refuse an unknown key
		if err != nil {
			return secsurface.Pack{}, fmt.Errorf("%w: file %s: check %s: re-encode: %v", secsurface.ErrPackInvalid, name, id, err)
		}
		var c secsurface.Check
		if err := decodeStrict(b, &c); err != nil {
			return secsurface.Pack{}, fmt.Errorf("%w: file %s: check %s: decode: %v", secsurface.ErrPackInvalid, name, id, err)
		}
		c.ID, c.Pack = id, p.ID
		p.Checks[id] = c
	}
	if err := p.Validate(l.knownClass); err != nil {
		return secsurface.Pack{}, fmt.Errorf("file %s: %w", name, err)
	}
	return p, nil
}

func decodeStrict(raw []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	return dec.Decode(v)
}

func sortedIDs[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
