package web

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"shinkansen/internal/config"
	"shinkansen/internal/engine"
)

type fsEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Exec bool   `json:"exec"`
	Size int64  `json:"size"`
}

// handleFS lists a directory on the server so the UI can pick an engine
// binary. Only logged-in admins reach it; they can already run any binary.
func (s *Server) handleFS(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		p, _ = os.Getwd()
	}
	if strings.HasPrefix(p, "~") {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// Open the nearest folder that exists: the configured engine path may
	// point at a file, or at something that isn't there yet (a new bot's
	// default ./engines/stockfish).
	requested := abs
	for {
		st, err := os.Stat(abs)
		if err == nil && st.IsDir() {
			break
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			abs, _ = os.Getwd()
			break
		}
		abs = parent
	}
	des, err := os.ReadDir(abs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	showHidden := r.URL.Query().Get("hidden") == "1"
	entries := []fsEntry{}
	for _, de := range des {
		if !showHidden && strings.HasPrefix(de.Name(), ".") {
			continue
		}
		// Stat follows symlinks (Homebrew bin/ is all symlinks).
		st, err := os.Stat(filepath.Join(abs, de.Name()))
		if err != nil {
			continue
		}
		e := fsEntry{Name: de.Name(), Dir: st.IsDir()}
		if !e.Dir {
			e.Size = st.Size()
			e.Exec = st.Mode()&0o111 != 0
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	parent := filepath.Dir(abs)
	if parent == abs {
		parent = ""
	}
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	var places []map[string]string
	for _, pl := range []struct{ label, path string }{
		{"Working dir", cwd}, {"Engines", filepath.Join(cwd, "engines")}, {"Home", home},
		{"Homebrew", "/opt/homebrew/bin"}, {"/usr/local/bin", "/usr/local/bin"}, {"/usr/games", "/usr/games"},
	} {
		if st, err := os.Stat(pl.path); err == nil && st.IsDir() && pl.path != "" {
			places = append(places, map[string]string{"label": pl.label, "path": pl.path})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path": abs, "requested": requested, "parent": parent, "entries": entries, "places": places,
		"sep": string(filepath.Separator),
	})
}

func (s *Server) handleDetect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil || req.Path == "" {
		writeErr(w, http.StatusBadRequest, errors.New("path required"))
		return
	}
	d, err := engine.Detect(req.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleEngineOptions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Engine config.EngineConfig `json:"engine"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	l, err := engine.ListOptions(req.Engine)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name": l.Name, "protocol": l.Protocol, "path": l.Path, "options": l.Options,
		"managed": engine.ManagedOptions,
	})
}
