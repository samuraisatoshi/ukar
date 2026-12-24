package icgapp_test

// CD-DEPLOY-MANIFEST-RETIRE: CorrectionsReady lets the retire of a manifest fail before its first write.

import (
	"errors"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func TestCorrectionsReady(t *testing.T) {
	store := newImportFakeStore()

	nothing := icgapp.NewService(store, &fakePolicyStore{})
	if err := nothing.CorrectionsReady(); !errors.Is(err, icg.ErrCorrectionUnavailable) || !strings.Contains(err.Error(), "correction store") {
		t.Errorf("nothing wired: want ErrCorrectionUnavailable that names the correction store, got %v", err)
	}

	onlyEvents := icgapp.NewService(store, &fakePolicyStore{})
	onlyEvents.SetEventStore(&fakeEventStore{})
	if err := onlyEvents.CorrectionsReady(); !errors.Is(err, icg.ErrCorrectionUnavailable) || !strings.Contains(err.Error(), "correction store") {
		t.Errorf("no correction store: want ErrCorrectionUnavailable that names the correction store, got %v", err)
	}

	onlyStore := icgapp.NewService(store, &fakePolicyStore{})
	onlyStore.SetCorrectionStore(&fakeCorrections{s: store})
	if err := onlyStore.CorrectionsReady(); !errors.Is(err, icg.ErrCorrectionUnavailable) || !strings.Contains(err.Error(), "audit trail") {
		t.Errorf("no audit trail: want ErrCorrectionUnavailable that names the audit trail, got %v", err)
	}

	ready := icgapp.NewService(store, &fakePolicyStore{})
	ready.SetCorrectionStore(&fakeCorrections{s: store})
	ready.SetEventStore(&fakeEventStore{})
	if err := ready.CorrectionsReady(); err != nil {
		t.Errorf("both wired: want nil, got %v", err)
	}
}
