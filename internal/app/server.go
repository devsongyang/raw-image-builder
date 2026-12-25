package app

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devsongyang/openstack-image-builder/internal/params"
	"github.com/devsongyang/openstack-image-builder/internal/pipeline"
	"github.com/devsongyang/openstack-image-builder/internal/profile"
	"github.com/devsongyang/openstack-image-builder/internal/webui"
)

type Server struct {
	Manager  *pipeline.Manager
	Profiles []profile.Profile
	ForceDry bool
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/profiles", s.handleProfiles)
	mux.HandleFunc("/api/defaults", s.handleDefaults)
	mux.HandleFunc("/api/runs", s.handleRuns)
	mux.HandleFunc("/api/runs/", s.handleRun)
	mux.Handle("/", s.staticHandler())
	return withCORS(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true, "dryRunDefault": s.ForceDry, "time": time.Now()})
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.Profiles)
}

func (s *Server) handleDefaults(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("profile")
	var prof profile.Profile
	var err error
	if id == "" {
		prof = profile.Default(s.Profiles)
	} else {
		prof, err = profile.ByID(s.Profiles, id)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	d := params.Defaults(prof)
	if s.ForceDry {
		d.DryRun = true
	}
	writeJSON(w, d)
}

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := s.Manager.Store.List()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, list)
	case http.MethodPost:
		var p params.Params
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		st, err := s.Manager.CreateRun(p)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, st)
	default:
		http.Error(w, "method not allowed", 405)
	}
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/runs/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	if len(parts) == 1 && r.Method == http.MethodGet {
		st, err := s.Manager.Store.Load(id)
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		writeJSON(w, st)
		return
	}
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	switch parts[1] {
	case "start":
		s.mutate(w, r, func() error { return s.Manager.Start(id) })
	case "next":
		s.mutate(w, r, func() error { return s.Manager.Next(id) })
	case "retry":
		s.mutate(w, r, func() error { return s.Manager.Retry(id) })
	case "cancel":
		s.mutate(w, r, func() error { return s.Manager.Cancel(id) })
	case "events":
		s.sse(w, r, id)
	case "logs":
		if len(parts) < 3 {
			http.Error(w, "step required", 400)
			return
		}
		var step int
		fmt.Sscanf(parts[2], "%d", &step)
		txt, err := s.Manager.Store.ReadLog(id, step)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, txt)
	case "screenshots":
		if len(parts) < 3 {
			http.Error(w, "name required", 400)
			return
		}
		name := filepath.Base(parts[2])
		http.ServeFile(w, r, filepath.Join(s.Manager.Store.RunDir(id), "screenshots", name))
	case "serial":
		http.ServeFile(w, r, filepath.Join(s.Manager.Store.RunDir(id), "logs", "qemu-bios-serial.log"))
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) mutate(w http.ResponseWriter, r *http.Request, fn func() error) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if err := fn(); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) sse(w http.ResponseWriter, r *http.Request, id string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch, cancel := s.Manager.Subscribe(id)
	defer cancel()
	if st, err := s.Manager.Store.Load(id); err == nil {
		raw, _ := json.Marshal(pipeline.Event{Type: "state", State: st})
		fmt.Fprintf(w, "data: %s\n\n", raw)
		flusher.Flush()
	}
	notify := r.Context().Done()
	for {
		select {
		case <-notify:
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			raw, _ := json.Marshal(ev)
			fmt.Fprintf(w, "data: %s\n\n", raw)
			flusher.Flush()
		}
	}
}

func (s *Server) staticHandler() http.Handler {
	sub, err := fs.Sub(webui.Dist, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, err.Error(), 500)
		})
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(sub, p); err != nil {
			r.URL.Path = "/"
			f, err := sub.Open("index.html")
			if err != nil {
				http.Error(w, "frontend missing", 500)
				return
			}
			defer f.Close()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.Copy(w, f)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func EnsureWorkDir(dir string) error {
	if err := os.MkdirAll(filepath.Join(dir, "runs"), 0o755); err != nil {
		return err
	}
	return nil
}
