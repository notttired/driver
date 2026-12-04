package api

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"driver/internal/jobs"
	"driver/internal/store"
)

func threadKey(j *store.Job, t *store.Thread) string {
	return strconv.FormatInt(j.ID, 10) + "/t" + strconv.FormatInt(t.ID, 10)
}

// threadParam reads ?thread=<id>.
func (a *API) threadParam(j *store.Job, r *http.Request) (*store.Thread, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("thread")), 10, 64)
	if err != nil {
		id = 0
	}
	return a.thread(j, id)
}

func (a *API) thread(j *store.Job, id int64) (*store.Thread, error) {
	if id <= 0 {
		return nil, fmt.Errorf("thread must be a thread id: %w", jobs.ErrBadInput)
	}
	return a.Svc.LookupThread(j, id)
}

// jobThread is POST /api/job/thread: {"slug", "op": new | fork | rename |
// model, "id"?, "name"?, "model"?}.
func (a *API) jobThread(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug  string `json:"slug"`
		Op    string `json:"op"`
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Model string `json:"model"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	j, err := a.Svc.Lookup(strings.TrimSpace(req.Slug))
	if err != nil {
		writeFailure(w, "thread", err)
		return
	}
	if req.Op == "new" {
		t, err := a.Svc.NewThread(j, req.Name, req.Model)
		if err != nil {
			log.Printf("thread new %s: refused: %v", j.Slug, err)
			writeThreadFailure(w, err)
			return
		}
		log.Printf("thread %s: opened %q (%d)", j.Slug, t.Name, t.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "thread": a.card(j, t, a.Svc.Tmux.Snapshot(), time.Now().Unix())})
		return
	}
	t, err := a.thread(j, req.ID)
	if err != nil {
		writeThreadFailure(w, err)
		return
	}
	name := t.Name
	switch req.Op {
	case "fork":
		fork, err := a.Svc.ForkThread(j, t, req.Name)
		if err != nil {
			log.Printf("thread fork %s %q: refused: %v", j.Slug, name, err)
			writeThreadFailure(w, err)
			return
		}
		log.Printf("thread %s: forked %q as %q (%d)", j.Slug, name, fork.Name, fork.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "thread": a.card(j, fork, a.Svc.Tmux.Snapshot(), time.Now().Unix())})
		return
	case "rename":
		err = a.Svc.RenameThread(j, t, req.Name)
	case "model":
		err = a.Svc.SetThreadModel(t, req.Model)
	default:
		writeError(w, http.StatusBadRequest, "op must be new, fork, rename or model")
		return
	}
	if err != nil {
		log.Printf("thread %s %s %q: refused: %v", req.Op, j.Slug, name, err)
		writeThreadFailure(w, err)
		return
	}
	log.Printf("thread %s %s %q", req.Op, j.Slug, name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) threadAction(name string, f func(*store.Job, *store.Thread) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Slug   string `json:"slug"`
			Thread int64  `json:"thread"`
		}
		if !decodePost(w, r, &req) {
			return
		}
		j, err := a.Svc.Lookup(strings.TrimSpace(req.Slug))
		if err != nil {
			writeFailure(w, name, err)
			return
		}
		t, err := a.thread(j, req.Thread)
		if err != nil {
			writeThreadFailure(w, err)
			return
		}
		if err := f(j, t); err != nil {
			log.Printf("%s %s · %s: refused: %v", name, j.Slug, t.Name, err)
			writeFailure(w, name, err)
			return
		}
		log.Printf("%s %s · %s", name, j.Slug, t.Name)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

func writeThreadFailure(w http.ResponseWriter, err error) {
	if isNotFound(err) {
		writeError(w, http.StatusNotFound, "no such thread")
		return
	}
	writeFailure(w, "thread", err)
}
