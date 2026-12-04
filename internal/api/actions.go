package api

import (
	"log"
	"net/http"
	"strings"

	"driver/internal/store"
)

// jobReq is the decoded {"slug"} body plus the project it resolved to.
type jobReq struct {
	Slug string `json:"slug"`
	job  *store.Job
}

// action wraps a {"slug"} → {"ok":true} verb on a project: POST only, 400 on
// bad JSON, 404 on an unknown slug, 409 on a refusal.
func (a *API) action(name string, f func(jobReq) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req jobReq
		if !decodePost(w, r, &req) {
			return
		}
		req.Slug = strings.TrimSpace(req.Slug)
		j, err := a.Svc.Lookup(req.Slug)
		if err != nil {
			writeFailure(w, name, err)
			return
		}
		req.job = j
		if err := f(req); err != nil {
			log.Printf("%s %s: refused: %v", name, req.Slug, err)
			writeFailure(w, name, err)
			return
		}
		log.Printf("%s %s", name, req.Slug)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

func (a *API) reorder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug    string  `json:"slug"`
		Column  string  `json:"column"`
		Threads []int64 `json:"threads"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	j, err := a.Svc.Lookup(strings.TrimSpace(req.Slug))
	if err != nil {
		writeFailure(w, "reorder", err)
		return
	}
	if err := a.Svc.Reorder(j, req.Column, req.Threads); err != nil {
		writeFailure(w, "reorder", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) columns(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug    string   `json:"slug"`
		Columns []string `json:"columns"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	j, err := a.Svc.Lookup(strings.TrimSpace(req.Slug))
	if err != nil {
		writeFailure(w, "columns", err)
		return
	}
	if err := a.Svc.SetColumns(j, req.Columns); err != nil {
		writeFailure(w, "columns", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) lanes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug string `json:"slug"`
		Op   string `json:"op"`
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	j, err := a.Svc.Lookup(strings.TrimSpace(req.Slug))
	if err != nil {
		writeFailure(w, "lanes", err)
		return
	}
	switch req.Op {
	case "add":
		l, err := a.Svc.AddLane(j, req.Name)
		if err != nil {
			writeFailure(w, "lanes", err)
			return
		}
		log.Printf("lane %d: added to %s as %q", l.ID, j.Slug, l.Name)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lane": webLane{ID: l.ID, Name: l.Name}})
	case "rename":
		if err := a.Svc.RenameLane(j, req.ID, req.Name); err != nil {
			writeLaneFailure(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "remove":
		if err := a.Svc.DeleteLane(j, req.ID); err != nil {
			writeLaneFailure(w, err)
			return
		}
		log.Printf("lane %d: removed from %s", req.ID, j.Slug)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusBadRequest, "op must be add, rename or remove")
	}
}

func writeLaneFailure(w http.ResponseWriter, err error) {
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "no such column")
		return
	}
	writeFailure(w, "lanes", err)
}

func (a *API) cardReq(w http.ResponseWriter, what, slug string, id int64) (*store.Job, *store.Thread, bool) {
	j, err := a.Svc.Lookup(strings.TrimSpace(slug))
	if err != nil {
		writeFailure(w, what, err)
		return nil, nil, false
	}
	t, err := a.thread(j, id)
	if err != nil {
		writeThreadFailure(w, err)
		return nil, nil, false
	}
	return j, t, true
}

func (a *API) jobLane(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug   string `json:"slug"`
		Thread int64  `json:"thread"`
		Lane   int64  `json:"lane"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	j, t, ok := a.cardReq(w, "lane", req.Slug, req.Thread)
	if !ok {
		return
	}
	if err := a.Svc.SetLane(j, t, req.Lane); err != nil {
		writeLaneFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) jobColor(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug   string `json:"slug"`
		Thread int64  `json:"thread"`
		Color  string `json:"color"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	_, t, ok := a.cardReq(w, "color", req.Slug, req.Thread)
	if !ok {
		return
	}
	if err := a.Svc.SetThreadColor(t, strings.TrimSpace(req.Color)); err != nil {
		writeFailure(w, "color", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) jobNotes(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		j, err := a.notesJob(strings.TrimSpace(q.Get("slug")), q.Get("job_dir"))
		if err != nil {
			writeFailure(w, "notes", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"text": j.Notes})
		return
	}
	var req struct {
		Slug   string `json:"slug"`
		JobDir string `json:"job_dir"`
		Op     string `json:"op"`
		Text   string `json:"text"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	j, err := a.notesJob(req.Slug, req.JobDir)
	if err != nil {
		writeFailure(w, "notes", err)
		return
	}
	switch req.Op {
	case "", "replace":
		err = a.Svc.SetNotes(j, req.Text)
	case "append":
		err = a.Svc.AppendNotes(j, req.Text)
	default:
		writeError(w, http.StatusBadRequest, "op must be replace or append")
		return
	}
	if err != nil {
		writeFailure(w, "notes", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// notesJob is the board's project by slug, or pi's by the dir it runs in.
func (a *API) notesJob(slug, jobDir string) (*store.Job, error) {
	if jobDir != "" {
		return a.Svc.LookupJobDir(jobDir)
	}
	return a.Svc.Lookup(slug)
}
