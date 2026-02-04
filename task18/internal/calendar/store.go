package calendar

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("event not found")
)

type Event struct {
	ID     int64
	UserID int64
	Date   time.Time
	Text   string
}

type Store struct {
	mu     sync.RWMutex
	nextID int64
	events map[int64]Event
}

func NewStore() *Store {
	return &Store{
		nextID: 1,
		events: make(map[int64]Event),
	}
}

func (s *Store) Create(userID int64, date time.Time, text string) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	e := Event{
		ID:     s.nextID,
		UserID: userID,
		Date:   normalizeDate(date),
		Text:   text,
	}
	s.nextID++
	s.events[e.ID] = e
	return e, nil
}

func (s *Store) Update(id int64, userID int64, date time.Time, text string) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, ok := s.events[id]
	if !ok {
		return Event{}, ErrNotFound
	}
	e := Event{
		ID:     id,
		UserID: userID,
		Date:   normalizeDate(date),
		Text:   text,
	}
	s.events[id] = e
	return e, nil
}

func (s *Store) Delete(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.events[id]; !ok {
		return ErrNotFound
	}
	delete(s.events, id)
	return nil
}

func (s *Store) EventsForDay(userID int64, day time.Time) []Event {
	start := normalizeDate(day)
	end := start.AddDate(0, 0, 1)
	return s.eventsInRange(userID, start, end)
}

func (s *Store) EventsForWeek(userID int64, anyDay time.Time) []Event {
	d := normalizeDate(anyDay)
	wd := int(d.Weekday())
	if wd == 0 {
		wd = 7
	}
	monday := d.AddDate(0, 0, -(wd - 1))
	end := monday.AddDate(0, 0, 7)
	return s.eventsInRange(userID, monday, end)
}

func (s *Store) EventsForMonth(userID int64, anyDay time.Time) []Event {
	d := normalizeDate(anyDay)
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := first.AddDate(0, 1, 0)
	return s.eventsInRange(userID, first, end)
}

func (s *Store) eventsInRange(userID int64, start, end time.Time) []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var out []Event
	for _, e := range s.events {
		if e.UserID != userID {
			continue
		}
		if !e.Date.Before(start) && e.Date.Before(end) {
			out = append(out, e)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Date.Equal(out[j].Date) {
			return out[i].ID < out[j].ID
		}
		return out[i].Date.Before(out[j].Date)
	})
	return out
}

func normalizeDate(t time.Time) time.Time {
	tt := t.In(time.UTC)
	return time.Date(tt.Year(), tt.Month(), tt.Day(), 0, 0, 0, 0, time.UTC)
}
