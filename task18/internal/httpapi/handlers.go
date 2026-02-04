package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"task18/internal/calendar"
)

type Server struct {
	store *calendar.Store
	mux   *http.ServeMux
}

func NewServer(store *calendar.Store) *Server {
	s := &Server{store: store, mux: http.NewServeMux()}

	s.mux.HandleFunc("/create_event", s.handleCreateEvent)
	s.mux.HandleFunc("/update_event", s.handleUpdateEvent)
	s.mux.HandleFunc("/delete_event", s.handleDeleteEvent)
	s.mux.HandleFunc("/events_for_day", s.handleEventsForDay)
	s.mux.HandleFunc("/events_for_week", s.handleEventsForWeek)
	s.mux.HandleFunc("/events_for_month", s.handleEventsForMonth)

	return s
}

func (s *Server) Handler() http.Handler {
	return Logging(s.mux)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, errorEnvelope{Error: msg})
}

func writeResult(w http.ResponseWriter, v any) {
	writeJSON(w, http.StatusOK, resultEnvelope{Result: v})
}

func isBusinessErr(err error) bool {
	return errors.Is(err, calendar.ErrNotFound)
}

func decodeParams(r *http.Request, dst any) error {
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			return err
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		return json.NewDecoder(r.Body).Decode(dst)
	}

	if err := r.ParseForm(); err != nil {
		return err
	}

	return errors.New("unsupported content type for this handler")
}

func toResponse(e calendar.Event) eventResponse {
	return eventResponse{
		ID:     e.ID,
		UserID: e.UserID,
		Date:   formatDate(e.Date),
		Event:  e.Text,
	}
}

func (s *Server) handleCreateEvent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusBadRequest, "method must be POST")
		return
	}

	userID, date, text, err := readCreateOrUpdate(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ev, err := s.store.Create(userID, date, text)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeResult(w, toResponse(ev))
}

func (s *Server) handleUpdateEvent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusBadRequest, "method must be POST")
		return
	}

	id, userID, date, text, err := readUpdate(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ev, err := s.store.Update(id, userID, date, text)
	if err != nil {
		if isBusinessErr(err) {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeResult(w, toResponse(ev))
}

func (s *Server) handleDeleteEvent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusBadRequest, "method must be POST")
		return
	}

	id, err := readDelete(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.store.Delete(id); err != nil {
		if isBusinessErr(err) {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeResult(w, "deleted")
}

func (s *Server) handleEventsForDay(w http.ResponseWriter, r *http.Request) {
	s.handleRange(w, r, "day")
}

func (s *Server) handleEventsForWeek(w http.ResponseWriter, r *http.Request) {
	s.handleRange(w, r, "week")
}

func (s *Server) handleEventsForMonth(w http.ResponseWriter, r *http.Request) {
	s.handleRange(w, r, "month")
}

func (s *Server) handleRange(w http.ResponseWriter, r *http.Request, mode string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusBadRequest, "method must be GET")
		return
	}

	userIDStr := r.URL.Query().Get("user_id")
	dateStr := r.URL.Query().Get("date")
	if userIDStr == "" || dateStr == "" {
		writeError(w, http.StatusBadRequest, "user_id and date are required")
		return
	}

	userID, err := parseInt64(userIDStr)
	if err != nil || userID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid user_id")
		return
	}
	date, err := parseDate(dateStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var events []calendar.Event
	switch mode {
	case "day":
		events = s.store.EventsForDay(userID, date)
	case "week":
		events = s.store.EventsForWeek(userID, date)
	case "month":
		events = s.store.EventsForMonth(userID, date)
	default:
		writeError(w, http.StatusInternalServerError, "unknown mode")
		return
	}

	resp := make([]eventResponse, 0, len(events))
	for _, e := range events {
		resp = append(resp, toResponse(e))
	}
	writeResult(w, resp)
}

type createReq struct {
	UserID int64  `json:"user_id"`
	Date   string `json:"date"`
	Event  string `json:"event"`
}

type updateReq struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Date   string `json:"date"`
	Event  string `json:"event"`
}

type deleteReq struct {
	ID int64 `json:"id"`
}

func readCreateOrUpdate(r *http.Request, requireID bool) (userID int64, date time.Time, text string, err error) {
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		var req createReq
		if requireID {
			return 0, time.Time{}, "", errors.New("internal: use readUpdate for JSON update")
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			return 0, time.Time{}, "", err
		}
		if req.UserID <= 0 {
			return 0, time.Time{}, "", errors.New("invalid user_id")
		}
		d, err := parseDate(req.Date)
		if err != nil {
			return 0, time.Time{}, "", err
		}
		if strings.TrimSpace(req.Event) == "" {
			return 0, time.Time{}, "", errors.New("event is required")
		}
		return req.UserID, d, req.Event, nil
	}

	if err := r.ParseForm(); err != nil {
		return 0, time.Time{}, "", err
	}
	userIDStr := r.FormValue("user_id")
	dateStr := r.FormValue("date")
	text = r.FormValue("event")

	if userIDStr == "" || dateStr == "" {
		return 0, time.Time{}, "", errors.New("user_id and date are required")
	}
	userID, err = parseInt64(userIDStr)
	if err != nil || userID <= 0 {
		return 0, time.Time{}, "", errors.New("invalid user_id")
	}
	date, err = parseDate(dateStr)
	if err != nil {
		return 0, time.Time{}, "", err
	}
	if strings.TrimSpace(text) == "" {
		return 0, time.Time{}, "", errors.New("event is required")
	}
	return userID, date, text, nil
}

func readUpdate(r *http.Request) (id int64, userID int64, date time.Time, text string, err error) {
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		var req updateReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			return 0, 0, time.Time{}, "", err
		}
		if req.ID <= 0 {
			return 0, 0, time.Time{}, "", errors.New("invalid id")
		}
		if req.UserID <= 0 {
			return 0, 0, time.Time{}, "", errors.New("invalid user_id")
		}
		d, err := parseDate(req.Date)
		if err != nil {
			return 0, 0, time.Time{}, "", err
		}
		if strings.TrimSpace(req.Event) == "" {
			return 0, 0, time.Time{}, "", errors.New("event is required")
		}
		return req.ID, req.UserID, d, req.Event, nil
	}

	if err := r.ParseForm(); err != nil {
		return 0, 0, time.Time{}, "", err
	}
	idStr := r.FormValue("id")
	userIDStr := r.FormValue("user_id")
	dateStr := r.FormValue("date")
	text = r.FormValue("event")

	if idStr == "" || userIDStr == "" || dateStr == "" {
		return 0, 0, time.Time{}, "", errors.New("id, user_id and date are required")
	}
	id, err = parseInt64(idStr)
	if err != nil || id <= 0 {
		return 0, 0, time.Time{}, "", errors.New("invalid id")
	}
	userID, err = parseInt64(userIDStr)
	if err != nil || userID <= 0 {
		return 0, 0, time.Time{}, "", errors.New("invalid user_id")
	}
	date, err = parseDate(dateStr)
	if err != nil {
		return 0, 0, time.Time{}, "", err
	}
	if strings.TrimSpace(text) == "" {
		return 0, 0, time.Time{}, "", errors.New("event is required")
	}
	return id, userID, date, text, nil
}

func readDelete(r *http.Request) (int64, error) {
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		var req deleteReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			return 0, err
		}
		if req.ID <= 0 {
			return 0, errors.New("invalid id")
		}
		return req.ID, nil
	}

	if err := r.ParseForm(); err != nil {
		return 0, err
	}
	idStr := r.FormValue("id")
	if idStr == "" {
		return 0, errors.New("id is required")
	}
	id, err := parseInt64(idStr)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}
