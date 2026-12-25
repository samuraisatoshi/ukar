package ontology

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

const (
	defaultMineMaxModules = 3
	hardCapMineModules    = 8
)

// UnmappedSymbol describes a code entity with no ontology edge yet.
type UnmappedSymbol struct {
	FQN         string
	Kind        string
	File        string
	Line        int
	ContentHash string
}

// UnmappedModule groups unmapped symbols under one module key.
type UnmappedModule struct {
	ModuleName string
	Symbols    []UnmappedSymbol
}

// UnmappedModuleReader returns modules containing symbols with no ontology links.
type UnmappedModuleReader interface {
	ListUnmappedModules(ctx context.Context, workspaceID, moduleFilter string, maxModules int) ([]UnmappedModule, error)
}

// MineInput configures a semantic ontology mining run.
type MineInput struct {
	WorkspaceID string
	Module      string
	MaxModules  int
}

// ModuleMineResult records accepted and rejected quarantined proposals for one module.
type ModuleMineResult struct {
	Module           string `json:"module"`
	Symbols          int    `json:"symbols"`
	Accepted         int    `json:"accepted"`
	Rejected         int    `json:"rejected"`
	SkippedUnchanged bool   `json:"skipped_unchanged,omitempty"`
	Error            string `json:"error,omitempty"`
}

// MineReport summarizes one ontology.mine execution.
type MineReport struct {
	WorkspaceID             string             `json:"workspace_id"`
	InferenceAvailable      bool               `json:"inference_available"`
	ModulesScanned          int                `json:"modules_scanned"`
	ModulesSkippedUnchanged int                `json:"modules_skipped_unchanged,omitempty"`
	Accepted                int                `json:"accepted"`
	Rejected                int                `json:"rejected"`
	Modules                 []ModuleMineResult `json:"modules,omitempty"`
}

// MiningService runs quarantined LLM semantic mining over unmapped DomainMap modules.
type MiningService struct {
	worker *LLMProposalWorker
	reader UnmappedModuleReader
}

// NewMiningService builds a MiningService backed by worker and reader.
func NewMiningService(worker *LLMProposalWorker, reader UnmappedModuleReader) *MiningService {
	return &MiningService{worker: worker, reader: reader}
}

// Run mines up to MaxModules unmapped modules and stores accepted proposals strictly in quarantine.
// Modules whose deterministic symbol content hash matches metadata.mined_hash are skipped at zero LLM cost.
func (s *MiningService) Run(ctx context.Context, in MineInput) (MineReport, error) {
	ws := strings.TrimSpace(in.WorkspaceID)
	if ws == "" {
		return MineReport{}, domain.ErrEmptyWorkspace
	}
	rep := MineReport{WorkspaceID: ws}
	if s.worker == nil || !s.worker.HasInference() {
		return rep, nil
	}
	rep.InferenceAvailable = true
	if s.reader == nil {
		return rep, nil
	}

	limit := in.MaxModules
	if limit <= 0 {
		limit = defaultMineMaxModules
	}
	if limit > hardCapMineModules {
		limit = hardCapMineModules
	}

	mods, err := s.reader.ListUnmappedModules(ctx, ws, strings.TrimSpace(in.Module), limit)
	if err != nil {
		return rep, err
	}
	for _, mod := range mods {
		syms := make([]string, 0, len(mod.Symbols))
		for _, sym := range mod.Symbols {
			if strings.TrimSpace(sym.FQN) == "" {
				continue
			}
			if sym.File != "" && sym.Line > 0 {
				syms = append(syms, fmt.Sprintf("%s (%s:%d)", sym.FQN, sym.File, sym.Line))
			} else {
				syms = append(syms, sym.FQN)
			}
		}
		if len(syms) == 0 {
			continue
		}
		modHash := computeModuleHash(mod.Symbols)
		if existing := s.worker.GetModuleMinedHash(ctx, ws, mod.ModuleName); existing != "" && existing == modHash {
			rep.ModulesSkippedUnchanged++
			rep.Modules = append(rep.Modules, ModuleMineResult{
				Module:           mod.ModuleName,
				Symbols:          len(syms),
				SkippedUnchanged: true,
			})
			continue
		}
		acc, rej, perr := s.worker.ProposeModule(ctx, ws, mod.ModuleName, syms)
		mr := ModuleMineResult{
			Module:   mod.ModuleName,
			Symbols:  len(syms),
			Accepted: acc,
			Rejected: rej,
		}
		if perr != nil {
			mr.Error = perr.Error()
		} else {
			s.worker.RecordModuleMinedHash(ctx, ws, mod.ModuleName, modHash)
		}
		rep.ModulesScanned++
		rep.Accepted += acc
		rep.Rejected += rej
		rep.Modules = append(rep.Modules, mr)
	}
	return rep, nil
}

func computeModuleHash(symbols []UnmappedSymbol) string {
	lines := make([]string, 0, len(symbols))
	for _, sym := range symbols {
		if strings.TrimSpace(sym.FQN) == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s|%s|%d|%s", sym.FQN, sym.File, sym.Line, sym.ContentHash))
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}
