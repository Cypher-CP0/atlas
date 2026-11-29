package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"strconv"

	"github.com/Cypher-CP0/atlas/internal/diagnostics"
	"github.com/Cypher-CP0/atlas/internal/diff"
	"github.com/Cypher-CP0/atlas/internal/export"
	"github.com/Cypher-CP0/atlas/internal/inventory"
	"github.com/Cypher-CP0/atlas/internal/store"
)

//go:embed ui/*
var assets embed.FS

func New(ctx context.Context, db *store.Store, host string) http.Handler {
	api := api{db: db}
	updates := liveUpdates{db: db, shutdown: ctx}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+diagnostics.HealthPath, api.health)
	mux.HandleFunc("GET /api/programs", api.programs)
	mux.HandleFunc("GET /api/live", updates.serve)
	mux.HandleFunc("GET /api/runs/{program}", api.runs)
	mux.HandleFunc("GET /api/graph/{program}", api.graph)
	mux.HandleFunc("GET /api/diff/{program}", api.diff)
	mux.HandleFunc("GET /api/history/{program}/{asset}", api.history)
	mux.HandleFunc("GET /api/export/{program}/{format}", api.download)
	mux.HandleFunc("GET /{$}", static("index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /atlas.css", static("atlas.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /atlas.js", static("atlas.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /favicon.svg", static("favicon.svg", "image/svg+xml"))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self' ws://"+host+"; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		if r.Host != host {
			http.Error(w, "Unexpected host", http.StatusMisdirectedRequest)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func static(name, contentType string) http.HandlerFunc {
	data, err := fs.ReadFile(assets, "ui/"+name)
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(data)
	}
}

type api struct{ db *store.Store }

func (a api) health(w http.ResponseWriter, r *http.Request) {
	revision, err := a.db.Revision(r.Context())
	writeJSON(w, diagnostics.Dashboard{Service: diagnostics.ServiceName, Revision: revision}, err)
}

func (a api) programs(w http.ResponseWriter, r *http.Request) {
	value, err := a.db.Programs(r.Context())
	writeJSON(w, value, err)
}

func (a api) runs(w http.ResponseWriter, r *http.Request) {
	program, before, ok := selection(w, r, "before")
	if !ok {
		return
	}
	const pageSize = 50
	runs, err := a.db.Runs(r.Context(), program, before, pageSize+1)
	var next int64
	if len(runs) > pageSize {
		runs = runs[:pageSize]
		next = runs[pageSize-1].ID
	}
	value := struct {
		Runs []store.Run `json:"runs"`
		Next int64       `json:"next"`
	}{runs, next}
	writeJSON(w, value, err)
}

func (a api) graph(w http.ResponseWriter, r *http.Request) {
	program, id, ok := selection(w, r, "run")
	if !ok {
		return
	}
	run, snapshot, err := a.db.Load(r.Context(), program, id)
	value := struct {
		Run      store.Run          `json:"run"`
		Snapshot inventory.Snapshot `json:"snapshot"`
	}{run, snapshot}
	writeJSON(w, value, err)
}

func (a api) diff(w http.ResponseWriter, r *http.Request) {
	program, id, ok := selection(w, r, "run")
	if !ok {
		return
	}
	query := r.URL.Query()
	baseline, err := diff.ParseBaseline(query.Get("against"), query.Get("last"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	value, err := diff.Load(r.Context(), a.db, program, id, baseline)
	if errors.Is(err, diff.ErrBaselineOrder) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, value, err)
}

func (a api) history(w http.ResponseWriter, r *http.Request) {
	program, id, ok := selection(w, r, "run")
	if !ok {
		return
	}
	asset := r.PathValue("asset")
	if !inventory.ValidID(asset) {
		http.Error(w, "Invalid asset identifier", http.StatusBadRequest)
		return
	}
	value, err := a.db.History(r.Context(), program, id, asset)
	writeJSON(w, value, err)
}

func (a api) download(w http.ResponseWriter, r *http.Request) {
	program, id, ok := selection(w, r, "run")
	if !ok {
		return
	}
	format := r.PathValue("format")
	media := export.MediaType(format)
	if media == "" {
		http.Error(w, "Unknown export format", http.StatusBadRequest)
		return
	}
	_, snapshot, err := a.db.Load(r.Context(), program, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var data bytes.Buffer
	if err := export.Write(&data, snapshot, format); err != nil {
		writeError(w, err)
		return
	}
	extension := format
	if format == "mermaid" {
		extension = "mmd"
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Disposition", `attachment; filename="atlas.`+extension+`"`)
	_, _ = w.Write(data.Bytes())
}

func selection(w http.ResponseWriter, r *http.Request, field string) (string, int64, bool) {
	program := r.PathValue("program")
	if !inventory.ValidID(program) {
		http.Error(w, "Invalid program identifier", http.StatusBadRequest)
		return "", 0, false
	}
	var id int64
	if raw := r.URL.Query().Get(field); raw != "" {
		var err error
		id, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 0 {
			http.Error(w, "Invalid run identifier", http.StatusBadRequest)
			return "", 0, false
		}
	}
	return program, id, true
}

func writeJSON(w http.ResponseWriter, value any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}

func writeError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "Inventory run not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, store.ErrAssetNotFound) {
		http.Error(w, "Asset not found in snapshot", http.StatusNotFound)
		return
	}
	log.Printf("read inventory: %v", err)
	http.Error(w, "Could not read inventory", http.StatusInternalServerError)
}
