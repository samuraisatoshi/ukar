package icghttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	icghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/icg"
)

// correctionStub records what the routes pass to the service and answers with a canned
// result; the embedded nil ICGSvc makes any other call fail loudly.
type correctionStub struct {
	icghttp.ICGSvc
	gotWS, gotID, gotReason, gotNewType, gotNewID string
	gotCascade                                    bool
	err                                           error
}

func (s *correctionStub) RemoveEntity(_ context.Context, ws, id, reason string, cascade bool) (icgapp.RemovalResult, error) {
	s.gotWS, s.gotID, s.gotReason, s.gotCascade = ws, id, reason, cascade
	if s.err != nil {
		return icgapp.RemovalResult{}, s.err
	}
	return icgapp.RemovalResult{EntityID: id, EdgesRemoved: []icgapp.EdgeRef{{ID: "e1"}}, ChildrenDetached: []string{}}, nil
}

func (s *correctionStub) UnlinkEdge(_ context.Context, ws, edgeID, reason string) (icgapp.EdgeRef, error) {
	s.gotWS, s.gotID, s.gotReason = ws, edgeID, reason
	if s.err != nil {
		return icgapp.EdgeRef{}, s.err
	}
	return icgapp.EdgeRef{ID: edgeID, FromID: "a", ToID: "b", RelationType: "uses"}, nil
}

func (s *correctionStub) RetypeEntity(_ context.Context, ws, id, newType, newID, reason string) (icgapp.RetypeResult, error) {
	s.gotWS, s.gotID, s.gotNewType, s.gotNewID, s.gotReason = ws, id, newType, newID, reason
	if s.err != nil {
		return icgapp.RetypeResult{}, s.err
	}
	return icgapp.RetypeResult{OldID: id, NewID: "prod:dataset:x", TypeID: newType, EdgesMoved: []icgapp.EdgeRef{}, ChildrenMoved: []string{}}, nil
}

func callCorrection(t *testing.T, stub *correctionStub, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	icghttp.NewICGHandlers(stub, "boot").Register(mux)
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "W1")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestEntityDeleteRoute_PassesReasonAndCascadeAndAnswersWithTheReport(t *testing.T) {
	for _, body := range []string{
		`{"entity_id":"prod:bucket:x","reason":"duplicate","cascade":true}`,
		`{"id":"prod:bucket:x","reason":"duplicate","cascade":true}`,
	} {
		stub := &correctionStub{}
		rec := callCorrection(t, stub, "/tools/icg.entity-delete", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%s", body, rec.Code, rec.Body.String())
		}
		if stub.gotWS != "W1" || stub.gotID != "prod:bucket:x" || stub.gotReason != "duplicate" || !stub.gotCascade {
			t.Errorf("%s: the route must pass workspace, id, reason and cascade, got %+v", body, stub)
		}
		var out icgapp.RemovalResult
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.EntityID != "prod:bucket:x" || len(out.EdgesRemoved) != 1 {
			t.Errorf("%s: want the removal report in the body, got %s (%v)", body, rec.Body.String(), err)
		}
	}
}

func TestEntityDeleteRoute_RequiresAnId(t *testing.T) {
	rec := callCorrection(t, &correctionStub{}, "/tools/icg.entity-delete", `{"reason":"x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status=%d, want 400", rec.Code)
	}
}

func TestCorrectionRoutes_MapServiceErrorsToStatuses(t *testing.T) {
	linked := &icg.HasLinksError{EntityID: "prod:bucket:x", EdgeIDs: []string{"e1"}, ChildIDs: []string{"kid"}}
	cases := []struct {
		name     string
		path     string
		body     string
		err      error
		want     int
		wantText string
	}{
		{"delete refused while linked", "/tools/icg.entity-delete", `{"id":"x","reason":"r"}`, linked, http.StatusConflict, "e1"},
		{"delete without reason", "/tools/icg.entity-delete", `{"id":"x"}`, icg.ErrReasonRequired, http.StatusBadRequest, "reason is required"},
		{"delete unknown entity", "/tools/icg.entity-delete", `{"id":"x","reason":"r"}`, icg.ErrEntityNotFound, http.StatusNotFound, ""},
		{"correction not wired", "/tools/icg.entity-delete", `{"id":"x","reason":"r"}`, icg.ErrCorrectionUnavailable, http.StatusServiceUnavailable, "not available"},
		{"unlink missing edge", "/tools/icg.edge-unlink", `{"id":"e9","reason":"r"}`, icg.ErrEdgeNotFound, http.StatusNotFound, ""},
		{"retype target taken", "/tools/icg.entity-retype", `{"id":"x","type_id":"dataset","reason":"r"}`, icg.ErrDuplicateEntity, http.StatusConflict, ""},
		{"retype breaks a relation", "/tools/icg.entity-retype", `{"id":"x","type_id":"dataset","reason":"r"}`, icg.ErrIncompatibleRelation, http.StatusBadRequest, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := callCorrection(t, &correctionStub{err: tc.err}, tc.path, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status=%d, want %d, body=%s", rec.Code, tc.want, rec.Body.String())
			}
			if tc.wantText != "" && !strings.Contains(rec.Body.String(), tc.wantText) {
				t.Errorf("body must say %q, got %s", tc.wantText, rec.Body.String())
			}
		})
	}
}

func TestEdgeUnlinkRoute_AcceptsIdOrEdgeId(t *testing.T) {
	for _, body := range []string{`{"id":"e1","reason":"gone"}`, `{"edge_id":"e1","reason":"gone"}`} {
		stub := &correctionStub{}
		rec := callCorrection(t, stub, "/tools/icg.edge-unlink", body)
		if rec.Code != http.StatusOK || stub.gotID != "e1" || stub.gotReason != "gone" || stub.gotWS != "W1" {
			t.Errorf("%s: status=%d got %+v body=%s", body, rec.Code, stub, rec.Body.String())
		}
	}
	if rec := callCorrection(t, &correctionStub{}, "/tools/icg.edge-unlink", `{"reason":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a request without an edge id must be 400, got %d", rec.Code)
	}
}

func TestEntityRetypeRoute_PassesEverythingAndRequiresIdAndType(t *testing.T) {
	stub := &correctionStub{}
	rec := callCorrection(t, stub, "/tools/icg.entity-retype", `{"id":"prod:bucket:x","type_id":"dataset","new_id":"prod:dataset:x","reason":"wrong type"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if stub.gotID != "prod:bucket:x" || stub.gotNewType != "dataset" || stub.gotNewID != "prod:dataset:x" || stub.gotReason != "wrong type" {
		t.Errorf("the route must pass id, type, new id and reason, got %+v", stub)
	}
	for _, body := range []string{`{"type_id":"dataset","reason":"r"}`, `{"id":"x","reason":"r"}`} {
		if rec := callCorrection(t, &correctionStub{}, "/tools/icg.entity-retype", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d", body, rec.Code)
		}
	}
}
