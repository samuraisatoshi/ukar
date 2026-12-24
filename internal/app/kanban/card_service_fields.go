package kbapp

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// FieldGet returns the value of the named field on the card identified by id.
// metadata.* paths are routed to GetMetadata (targeted JSONB read).
func (s *CardService) FieldGet(ctx context.Context, id, key string) (interface{}, error) {
	if kanban.IsMetadataPath(key) && s.ports.Metadata != nil {
		return s.ports.Metadata.GetMetadata(ctx, id, kanban.MetadataKey(key))
	}
	c, err := s.ports.Reader.GetCard(ctx, id)
	if err != nil {
		return nil, err
	}
	return kanban.GetField(c, key)
}

// FieldSet atomically writes rawValue to the writable path key on the card.
// gates[N].evidence → GateRepo; metadata.* → SetMetadata (jsonb_set);
// sprint_id → same ErrSprintFrozen guard as AssignSprint (CD-KANBAN-SPRINT-SWAP-ERROR-MAPPING,
// closes the bypass where field-set could silently reassign a card into an
// active sprint's frozen scope); all others → load+mutate+save.
func (s *CardService) FieldSet(ctx context.Context, id, key, rawValue string) error {
	if !kanban.IsWritablePath(key) {
		return kanban.ErrFieldNotWritable
	}
	if m := kanban.GatesEvidencePath.FindStringSubmatch(key); m != nil {
		n, _ := strconv.Atoi(m[1])
		return s.setGateEvidence(ctx, id, n, rawValue)
	}
	if kanban.IsMetadataPath(key) && s.ports.Metadata != nil {
		metaKey := kanban.MetadataKey(key)
		if err := s.ports.Metadata.SetMetadata(ctx, id, metaKey, rawValue); err != nil {
			return err
		}
		if strings.HasPrefix(metaKey, "ontology.") {
			s.emitCardOntologyByID(ctx, id)
		}
		return nil
	}
	if key == "sprint_id" || key == "sprintId" {
		if err := s.checkSprintFreeze(ctx, rawValue); err != nil {
			return err
		}
	}
	return s.mutateErr(ctx, id, func(c *kanban.Card) error {
		return kanban.SetCardField(c, key, rawValue)
	})
}

// setGateEvidence updates Evidence on the gate at index (phase asc, name asc).
func (s *CardService) setGateEvidence(ctx context.Context, cardID string, index int, evidence string) error {
	gates, err := s.ports.Gates.ListGates(ctx, cardID)
	if err != nil {
		return err
	}
	sort.Slice(gates, func(i, j int) bool {
		if gates[i].Phase != gates[j].Phase {
			return gates[i].Phase < gates[j].Phase
		}
		return gates[i].Name < gates[j].Name
	})
	if index < 0 || index >= len(gates) {
		return kanban.ErrIndexOutOfRange
	}
	g := gates[index]
	g.Evidence = evidence
	return s.ports.Gates.SaveGate(ctx, g)
}

// ArrayOp applies op (add|remove) to the named array on the card.
// Supported arrays: "ac". Returns ErrInvalidArrayOp for unknown ops.
func (s *CardService) ArrayOp(ctx context.Context, id, array, op, rawValue string, index int) error {
	switch op {
	case "add":
		return s.mutateErr(ctx, id, func(c *kanban.Card) error {
			return kanban.ArrayAdd(c, array, rawValue)
		})
	case "remove":
		return s.mutateErr(ctx, id, func(c *kanban.Card) error {
			return kanban.ArrayRemove(c, array, index)
		})
	default:
		return fmt.Errorf("%w: %s", kanban.ErrInvalidArrayOp, op)
	}
}
