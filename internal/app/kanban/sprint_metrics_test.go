package kbapp

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CD-729: sprint metrics computed from real card timestamps.

func cardWithTimes(id, sprintID string, started, done time.Time) kanban.Card {
	c, _ := kanban.NewCard(id, "", "t", "[[d]]", kanban.PriorityHigh, started, nil)
	c.SprintID = sprintID
	c.Status = kanban.StatusDone
	c.StartedAt = started
	c.DoneAt = done
	return c
}

func TestMetrics_WorkDurationFromCardTimestamps(t *testing.T) {
	ctx := context.Background()
	clk := newClock()
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	sp, _ := kanban.NewSprint("SP-M1", "M1", "deliver", 3, clk.Now())
	sp.VelocityActual = 2
	_ = sr.SaveSprint(ctx, sp)

	t0 := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	_ = cr.SaveCard(ctx, cardWithTimes("CD-A", "SP-M1", t0, t0.Add(2*time.Hour)))
	_ = cr.SaveCard(ctx, cardWithTimes("CD-B", "SP-M1", t0.Add(time.Hour), t0.Add(26*time.Hour)))
	svc := NewSprintService(sr, cr, clk)

	m, err := svc.Metrics(ctx, "SP-M1")
	if err != nil {
		t.Fatalf("Metrics: %v", err)
	}
	// max(done)=t0+26h, min(start)=t0 → 26h = 93600s.
	if m.WorkDurationSeconds == nil {
		t.Fatalf("work_duration_seconds is nil, want 93600")
	}
	if *m.WorkDurationSeconds != 93600 {
		t.Fatalf("work_duration_seconds = %v, want 93600", *m.WorkDurationSeconds)
	}
	// Previsto×real.
	if m.VelocityPlanned != 3 || m.VelocityActual != 2 || m.VelocityDeviation != -1 {
		t.Fatalf("velocity planned=%d actual=%d deviation=%d, want 3/2/-1",
			m.VelocityPlanned, m.VelocityActual, m.VelocityDeviation)
	}
	// CompletionRate legacy still computed.
	if m.CompletionRate < 0.66 || m.CompletionRate > 0.67 {
		t.Fatalf("completion_rate = %v, want ~0.667", m.CompletionRate)
	}
}

func TestMetrics_Burndown(t *testing.T) {
	ctx := context.Background()
	clk := newClock()
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	sp, _ := kanban.NewSprint("SP-M2", "M2", "deliver", 2, clk.Now())
	_ = sr.SaveSprint(ctx, sp)

	t0 := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	_ = cr.SaveCard(ctx, cardWithTimes("CD-A", "SP-M2", t0, t0.Add(2*time.Hour)))           // done 06-01
	_ = cr.SaveCard(ctx, cardWithTimes("CD-B", "SP-M2", t0.Add(time.Hour), t0.Add(26*time.Hour))) // done 06-02
	svc := NewSprintService(sr, cr, clk)

	m, err := svc.Metrics(ctx, "SP-M2")
	if err != nil {
		t.Fatalf("Metrics: %v", err)
	}
	if len(m.Burndown) != 2 {
		t.Fatalf("burndown len = %d, want 2 (%+v)", len(m.Burndown), m.Burndown)
	}
	d1, d2 := m.Burndown[0], m.Burndown[1]
	if d1.Day != "2026-06-01" || d1.Remaining != 1 || d1.DoneCumulative != 1 {
		t.Fatalf("day1 = %+v, want {2026-06-01 remaining=1 done=1}", d1)
	}
	if d2.Day != "2026-06-02" || d2.Remaining != 0 || d2.DoneCumulative != 2 {
		t.Fatalf("day2 = %+v, want {2026-06-02 remaining=0 done=2}", d2)
	}
}

func TestMetrics_SprintWithoutCards(t *testing.T) {
	ctx := context.Background()
	clk := newClock()
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	sp, _ := kanban.NewSprint("SP-M3", "M3", "deliver", 5, clk.Now())
	_ = sr.SaveSprint(ctx, sp)
	svc := NewSprintService(sr, cr, clk)

	m, err := svc.Metrics(ctx, "SP-M3")
	if err != nil {
		t.Fatalf("Metrics: %v", err)
	}
	if m.WorkDurationSeconds != nil {
		t.Fatalf("work_duration_seconds = %v, want nil for empty sprint", *m.WorkDurationSeconds)
	}
	if len(m.Burndown) != 0 {
		t.Fatalf("burndown len = %d, want 0 for empty sprint", len(m.Burndown))
	}
	if m.VelocityPlanned != 5 {
		t.Fatalf("velocity_planned = %d, want 5", m.VelocityPlanned)
	}
}
