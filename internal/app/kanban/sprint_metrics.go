package kbapp

import (
	"context"
	"sort"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// BurndownPoint is one day in the sprint burndown series: the number of cards
// still open at end-of-day and the cumulative count completed by then.
type BurndownPoint struct {
	Day            string `json:"day"`             // YYYY-MM-DD (UTC)
	Remaining      int    `json:"remaining"`       // totalCards - DoneCumulative
	DoneCumulative int    `json:"done_cumulative"` // cards done on/before this day
}

// SprintMetrics holds derived performance indicators for a sprint. The CD-729
// work-based fields are additive — existing consumers of the legacy fields are
// unaffected.
type SprintMetrics struct {
	SprintID                string   `json:"sprint_id"`
	DurationSeconds         *float64 `json:"duration_seconds"`           // legacy: ClosedAt - StartedAt (sprint wall-clock); null if not closed
	PlanningLeadTimeSeconds *float64 `json:"planning_lead_time_seconds"` // StartedAt - CreatedAt; null if not started
	CompletionRate          float64  `json:"completion_rate"`            // VelocityActual / VelocityPlanned; 0 if unplanned
	// CD-729 — work-based metrics derived from real card timestamps.
	WorkDurationSeconds *float64        `json:"work_duration_seconds"` // max(card.DoneAt) - min(card.StartedAt); null if no started+done cards
	VelocityPlanned     int             `json:"velocity_planned"`
	VelocityActual      int             `json:"velocity_actual"`
	VelocityDeviation   int             `json:"velocity_deviation"` // VelocityActual - VelocityPlanned
	Burndown            []BurndownPoint `json:"burndown"`           // per-day remaining cards; empty when no card has started
}

// Metrics returns derived performance indicators for a sprint. Legacy fields are
// read from the sprint's own persisted state; the CD-729 work-based fields are
// computed from the real card timestamps (StartedAt / DoneAt) of the sprint's
// cards — not from the sprint's open/close wall-clock.
func (s *SprintService) Metrics(ctx context.Context, sprintID string) (SprintMetrics, error) {
	sp, err := s.repo.GetSprint(ctx, sprintID)
	if err != nil {
		return SprintMetrics{}, err
	}
	m := SprintMetrics{
		SprintID:          sprintID,
		VelocityPlanned:   sp.VelocityPlanned,
		VelocityActual:    sp.VelocityActual,
		VelocityDeviation: sp.VelocityActual - sp.VelocityPlanned,
	}
	if !sp.StartedAt.IsZero() && !sp.ClosedAt.IsZero() {
		d := sp.ClosedAt.Sub(sp.StartedAt).Seconds()
		m.DurationSeconds = &d
	}
	if !sp.StartedAt.IsZero() {
		lt := sp.StartedAt.Sub(sp.CreatedAt).Seconds()
		m.PlanningLeadTimeSeconds = &lt
	}
	if sp.VelocityPlanned > 0 {
		m.CompletionRate = float64(sp.VelocityActual) / float64(sp.VelocityPlanned)
	}
	cards, err := s.cards.BySprint(ctx, sprintID)
	if err != nil {
		return SprintMetrics{}, err
	}
	m.WorkDurationSeconds = workDurationSeconds(cards)
	m.Burndown = burndown(cards)
	return m, nil
}

// workDurationSeconds returns max(DoneAt) - min(StartedAt) across the sprint's
// cards, or nil when no card has a start or none has reached done.
func workDurationSeconds(cards []kanban.Card) *float64 {
	var minStart, maxDone time.Time
	for _, c := range cards {
		if !c.StartedAt.IsZero() && (minStart.IsZero() || c.StartedAt.Before(minStart)) {
			minStart = c.StartedAt
		}
		if !c.DoneAt.IsZero() && c.DoneAt.After(maxDone) {
			maxDone = c.DoneAt
		}
	}
	if minStart.IsZero() || maxDone.IsZero() || !maxDone.After(minStart) {
		return nil
	}
	d := maxDone.Sub(minStart).Seconds()
	return &d
}

// burndown builds a per-day series of remaining (open) cards from the sprint's
// card timestamps, spanning the first start day through the last done day.
// Returns an empty slice when no card has been started.
func burndown(cards []kanban.Card) []BurndownPoint {
	total := len(cards)
	var minStart, maxDone time.Time
	doneAts := make([]time.Time, 0, total)
	for _, c := range cards {
		if !c.StartedAt.IsZero() && (minStart.IsZero() || c.StartedAt.Before(minStart)) {
			minStart = c.StartedAt
		}
		if !c.DoneAt.IsZero() {
			doneAts = append(doneAts, c.DoneAt)
			if c.DoneAt.After(maxDone) {
				maxDone = c.DoneAt
			}
		}
	}
	if minStart.IsZero() {
		return []BurndownPoint{}
	}
	end := maxDone
	if end.Before(minStart) {
		end = minStart
	}
	sort.Slice(doneAts, func(i, j int) bool { return doneAts[i].Before(doneAts[j]) })
	points := make([]BurndownPoint, 0)
	for d := dayFloor(minStart); !d.After(dayFloor(end)); d = d.AddDate(0, 0, 1) {
		dayEnd := d.AddDate(0, 0, 1)
		done := 0
		for _, dd := range doneAts {
			if dd.Before(dayEnd) {
				done++
			}
		}
		points = append(points, BurndownPoint{
			Day:            d.Format("2006-01-02"),
			Remaining:      total - done,
			DoneCumulative: done,
		})
	}
	return points
}

// dayFloor truncates a timestamp to midnight UTC.
func dayFloor(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}
