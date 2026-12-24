package secsurface

// stack.go — the stack resolver: which packs are active for one workspace commit (CD-SECSURF-STACK-RESOLVER).
// Rules: obsidian-vault/12-Scope-Docs/CD-SECSURF-STACK-RESOLVER.md.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// FindingUnknownStackSurface: the tree shows a tech that no loaded pack covers.
const FindingUnknownStackSurface = "unknown-stack-surface"

// FindingUnscannedSubmodule: the commit holds a submodule; the resolver does not read inside it.
const FindingUnscannedSubmodule = "unscanned-submodule"

// Finding is a resolver finding. The stack reading findings (unknown_tech) are copied in.
type Finding struct {
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

// StackVocab holds the closed sets that pack activation names must use.
type StackVocab struct {
	Tech     func(string) bool
	Platform func(string) bool
	ICGType  func(string) bool
	Markers  MarkerVocab
}

// StackInputs are the non-pack inputs of one resolution. The app layer fills them.
type StackInputs struct {
	Commit         string     `json:"commit"`
	Techs          []string   `json:"techs"`
	TechFindings   []Finding  `json:"tech_findings,omitempty"`
	Platforms      []string   `json:"platforms"`
	PlatformSource string     `json:"platform_source"`
	ManifestTypes  []string   `json:"manifest_types"`
	ICGTypes       []string   `json:"icg_types"`
	Markers        MarkerScan `json:"markers"`
	Submodules     []string   `json:"submodules,omitempty"`
	TechVocabHash  string     `json:"tech_vocab_hash"`
}

// ActivePack is one active pack and every source that turned it on.
type ActivePack struct {
	ID      string   `json:"id"`
	Layer   Layer    `json:"layer"`
	Sources []string `json:"sources"`
}

// Resolution is the resolver output. InputsHash covers every input that is not in the commit tree.
type Resolution struct {
	Commit       string       `json:"commit"`
	Active       []ActivePack `json:"active"`
	Findings     []Finding    `json:"findings"`
	SkippedFiles int          `json:"skipped_files"`
	InputsHash   string       `json:"inputs_hash"`
}

// ValidateActivation refuses an unknown activation name and a non-genome pack with no activation key.
func ValidateActivation(packs []Pack, v StackVocab) error {
	seen := map[string]string{}
	for _, p := range packs {
		if prev, dup := seen[p.ID]; dup {
			return fmt.Errorf("%w: pack %s (file %s): duplicate pack id, also in file %s", ErrPackInvalid, p.ID, p.File, prev)
		}
		seen[p.ID] = p.File
		where := fmt.Sprintf("pack %s (file %s)", p.ID, p.File)
		if p.Layer == LayerGenome {
			if !p.Activation.empty() {
				return fmt.Errorf("%w: %s: a genome pack is always active; remove the activation keys", ErrPackInvalid, where)
			}
			continue
		}
		if p.Activation.empty() {
			return fmt.Errorf("%w: %s: no activation key; set always, techs, platforms or icg_types", ErrPackInvalid, where)
		}
		for _, set := range []struct {
			key   string
			names []string
			known func(string) bool
		}{{"techs", p.Techs, v.Tech}, {"platforms", p.Platforms, v.Platform}, {"icg_types", p.ICGTypes, v.ICGType}} {
			for _, n := range set.names {
				if !set.known(n) {
					return fmt.Errorf("%w: %s: %s: unknown name %q", ErrPackInvalid, where, set.key, n)
				}
			}
		}
	}
	return nil
}

// Resolve gives the active packs as the union of the sources. It never drops a pack silently:
// an invalid activation is an error, and a marker tech with no pack is a finding.
func Resolve(packs []Pack, v StackVocab, in StackInputs) (Resolution, error) {
	if in.Commit == "" {
		return Resolution{}, fmt.Errorf("%w: resolve: no commit", ErrPackInvalid)
	}
	if err := ValidateActivation(packs, v); err != nil {
		return Resolution{}, err
	}
	techSrc := map[string][]string{}
	for _, t := range in.Techs {
		techSrc[t] = append(techSrc[t], "tech_stack:"+t)
	}
	for _, t := range sortedKeys(in.Markers.Hits) {
		techSrc[t] = append(techSrc[t], "marker:"+t+"@"+in.Markers.Hits[t])
	}
	platformSrc := "platform:" + in.PlatformSource + ":"
	covered := map[string]bool{}
	out := Resolution{Commit: in.Commit, Active: []ActivePack{}, Findings: append([]Finding{}, in.TechFindings...), SkippedFiles: in.Markers.Skipped}
	for _, p := range packs {
		var src []string
		if p.Layer == LayerGenome {
			src = append(src, "layer:genome")
		}
		if p.Always {
			src = append(src, "always")
		}
		for _, t := range p.Techs {
			covered[t] = true
			src = append(src, techSrc[t]...)
		}
		src = append(src, sourcesOf(p.Platforms, in.Platforms, platformSrc)...)
		src = append(src, sourcesOf(p.ICGTypes, in.ManifestTypes, "deploy_manifest:")...)
		src = append(src, sourcesOf(p.ICGTypes, in.ICGTypes, "icg_type:")...)
		if len(src) > 0 {
			out.Active = append(out.Active, ActivePack{ID: p.ID, Layer: p.Layer, Sources: dedupSorted(src)})
		}
	}
	for _, t := range sortedKeys(in.Markers.Hits) {
		if !covered[t] {
			out.Findings = append(out.Findings, Finding{Kind: FindingUnknownStackSurface, Value: t,
				Reason: "the tree shows this tech at " + in.Markers.Hits[t] + ", and no loaded pack covers it"})
		}
	}
	for _, s := range dedupSorted(in.Submodules) {
		out.Findings = append(out.Findings, Finding{Kind: FindingUnscannedSubmodule, Value: s,
			Reason: "the commit holds a submodule at this path; its files are not scanned"})
	}
	sort.Slice(out.Active, func(i, j int) bool { return out.Active[i].ID < out.Active[j].ID })
	sort.SliceStable(out.Findings, func(i, j int) bool {
		a, b := out.Findings[i], out.Findings[j]
		return a.Kind < b.Kind || (a.Kind == b.Kind && a.Value < b.Value)
	})
	h, err := inputsHash(in, v.Markers.Hash)
	if err != nil {
		return Resolution{}, err
	}
	out.InputsHash = h
	return out, nil
}

func sourcesOf(wanted, have []string, prefix string) []string {
	has := map[string]bool{}
	for _, h := range have {
		has[h] = true
	}
	var out []string
	for _, w := range wanted {
		if has[w] {
			out = append(out, prefix+w)
		}
	}
	return out
}

func dedupSorted(in []string) []string {
	set := map[string]bool{}
	for _, s := range in {
		set[s] = true
	}
	return sortedSet(set)
}

// inputsHash is SHA-256 over the canonical JSON of the inputs with sorted lists.
func inputsHash(in StackInputs, markerVocabHash string) (string, error) {
	c := in
	for _, l := range []*[]string{&c.Techs, &c.Platforms, &c.ManifestTypes, &c.ICGTypes, &c.Submodules} {
		*l = dedupSorted(*l)
	}
	c.TechFindings = append([]Finding(nil), in.TechFindings...)
	sort.Slice(c.TechFindings, func(i, j int) bool { return c.TechFindings[i].Value < c.TechFindings[j].Value })
	b, err := json.Marshal(struct {
		In          StackInputs `json:"in"`
		MarkerVocab string      `json:"marker_vocab_hash"`
	}{c, markerVocabHash})
	if err != nil {
		return "", fmt.Errorf("resolve: inputs hash: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
