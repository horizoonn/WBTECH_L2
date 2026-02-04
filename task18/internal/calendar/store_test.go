package calendar

import (
	"testing"
	"time"
)

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("bad date: %v", err)
	}
	return d.UTC()
}

func TestCreateAndEventsForDay(t *testing.T) {
	s := NewStore()

	_, _ = s.Create(1, mustDate(t, "2026-02-01"), "a")
	_, _ = s.Create(1, mustDate(t, "2026-02-01"), "b")
	_, _ = s.Create(1, mustDate(t, "2026-02-02"), "c")
	_, _ = s.Create(2, mustDate(t, "2026-02-01"), "x")

	got := s.EventsForDay(1, mustDate(t, "2026-02-01"))
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
	if got[0].Text != "a" || got[1].Text != "b" {
		t.Fatalf("unexpected texts: %#v", got)
	}
}

func TestUpdateDelete(t *testing.T) {
	s := NewStore()
	ev, _ := s.Create(1, mustDate(t, "2026-02-01"), "old")

	updated, err := s.Update(ev.ID, 1, mustDate(t, "2026-02-03"), "new")
	if err != nil {
		t.Fatalf("update err: %v", err)
	}
	if updated.Text != "new" || updated.Date.Format("2006-01-02") != "2026-02-03" {
		t.Fatalf("bad update: %#v", updated)
	}

	if err := s.Delete(ev.ID); err != nil {
		t.Fatalf("delete err: %v", err)
	}
	if err := s.Delete(ev.ID); err == nil {
		t.Fatalf("expected ErrNotFound on second delete")
	}
}

func TestWeekMonth(t *testing.T) {
	s := NewStore()

	_, _ = s.Create(1, mustDate(t, "2026-01-31"), "in-week")
	_, _ = s.Create(1, mustDate(t, "2026-02-01"), "in-week2")
	_, _ = s.Create(1, mustDate(t, "2026-02-05"), "out-week")

	week := s.EventsForWeek(1, mustDate(t, "2026-02-01"))
	if len(week) != 2 {
		t.Fatalf("want 2 week events, got %d", len(week))
	}

	month := s.EventsForMonth(1, mustDate(t, "2026-02-01"))
	if len(month) != 2 {
		t.Fatalf("want 2 month events, got %d", len(month))
	}
}
