package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"shinkansen/internal/schedule"
)

func (s *Server) handleSchedules(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"schedules":  s.Schedules.List(),
		"token_hint": maskToken(s.Schedules.Token()),
		"choices":    schedule.Allowed,
	})
}

func scheduleErr(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, schedule.ErrNotFound) {
		code = http.StatusNotFound
	}
	writeErr(w, code, err)
}

// handlePutSchedule creates a schedule, or replaces the one in the path.
func (s *Server) handlePutSchedule(w http.ResponseWriter, r *http.Request) {
	var sc schedule.Schedule
	if err := readJSON(r, &sc); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	sc.ID = r.PathValue("sid")
	id, err := s.Schedules.Put(sc)
	if err != nil {
		scheduleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	if err := s.Schedules.Delete(r.PathValue("sid")); err != nil {
		scheduleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleScheduleAccount tells whose token the scheduler has, and the teams
// it can hold tournaments for.
func (s *Server) handleScheduleAccount(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	u, teams, err := s.Schedules.Account(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	type team struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	out := []team{}
	for _, t := range teams {
		out = append(out, team{t.ID, t.Name})
	}
	writeJSON(w, http.StatusOK, map[string]any{"username": u.Username, "teams": out})
}

func (s *Server) handleScheduleToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Schedules.SetToken(req.Token); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token_hint": maskToken(s.Schedules.Token())})
}
