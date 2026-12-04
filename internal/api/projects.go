package api

import (
	"log"
	"net/http"
	"strings"

	"driver/internal/jobs"
	"driver/internal/store"
)

// project is POST /api/project: {"op": create | edit | close | reopen |
// delete | order, "slug"?, "name"?, "label"?, "color"?, "model"?, "dir"?,
// "like"?, "order"?}.
func (a *API) project(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Op    string   `json:"op"`
		Slug  string   `json:"slug"`
		Name  *string  `json:"name"`
		Label *string  `json:"label"`
		Color *string  `json:"color"`
		Model *string  `json:"model"`
		Dir   string   `json:"dir"`
		Like  string   `json:"like"`
		Order []string `json:"order"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	fail := func(err error) {
		log.Printf("project %s %s: refused: %v", req.Op, req.Slug, err)
		writeFailure(w, "project", err)
	}
	text := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	slug := strings.TrimSpace(req.Slug)
	var j *store.Job
	var err error
	switch req.Op {
	case "create":
		var like *store.Job
		if req.Like != "" {
			if like, err = a.Svc.Lookup(strings.TrimSpace(req.Like)); err != nil {
				fail(err)
				return
			}
		}
		j, err = a.Svc.CreateProject(text(req.Name), req.Dir, text(req.Model), like)
	case "order":
		if err = a.Svc.SetProjectOrder(req.Order); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case "reopen":
		if slug == "" {
			j, err = a.Svc.LastClosed()
		} else {
			j, err = a.Svc.Lookup(slug)
		}
		if err == nil {
			err = a.Svc.ReopenProject(j)
		}
	case "edit", "close", "delete":
		if j, err = a.Svc.Lookup(slug); err != nil {
			break
		}
		switch req.Op {
		case "edit":
			j, err = a.Svc.EditProject(j, jobs.ProjectEdit{Name: req.Name, Label: req.Label, Color: req.Color, Model: req.Model})
		case "close":
			err = a.Svc.CloseProject(j)
		case "delete":
			err = a.Svc.DeleteProject(j)
		}
	default:
		writeError(w, http.StatusBadRequest, "op must be create, edit, close, reopen, delete or order")
		return
	}
	if err != nil {
		fail(err)
		return
	}
	log.Printf("project %s %s", req.Op, j.Slug)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "slug": j.Slug})
}
