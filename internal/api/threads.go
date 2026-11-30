package api

import (
	"cmp"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"driver/internal/jobs"
	"driver/internal/store"
)

// webThread is one tab of a job (docs/API.md "Threads").
type webThread struct {
	ID        int64        `json:"id"`
	Name      string       `json:"name"`
	Live      bool         `json:"live"`
	Pi        *jobs.PiInfo `json:"pi,omitempty"`
	Retryable bool         `json:"retryable,omitempty"`
	StartedAt int64        `json:"started_at,omitempty"`
	Attention bool         `json:"attention,omitempty"`
	Issue     string       `json:"issue,omitempty"`
	PRs       []string     `json:"prs,omitempty"`
}

// threadsOf is the job's open tabs in their order, as the daemon reads
// them, and the observations behind them, for Observe.
func (a *API) threadsOf(j *store.Job, snap jobs.Liveness, now int64) ([]webThread, []jobs.Observation, error) {
	threads, err := a.Svc.OpenThreads(j)
	if err != nil {
		return nil, nil, err
	}
	tabs := make([]webThread, 0, len(threads))
	obsOf := make(map[int64]jobs.Observation, len(threads))
	for _, t := range threads {
		live := snap.Live(jobs.ThreadSessionName(j, t))
		status := a.Svc.Cfg.ReadThreadStatus(j, t)
		obs := jobs.ObserveThread(j.State, t.StartedAt, live, status, now)
		wt := webThread{ID: t.ID, Name: t.Name, Live: live, Pi: obs.Pi, StartedAt: t.StartedAt, Attention: t.AttentionAt != 0, Issue: t.IssueURL, PRs: t.PRURLs}
		if obs.State == "blocked" {
			if conv, err := a.conversations.recordOf(threadKey(j, t), t.PiSession); err == nil {
				wt.Retryable = jobs.PlanThreadRetry(live, status, conv)
				if msg, failed := conv.Failed(); failed {
					wt.Pi.Error = cmp.Or(msg, "error")
				}
			}
		}
		tabs = append(tabs, wt)
		obsOf[t.ID] = obs
	}
	tabs = a.orderTabs(j, tabs)
	all := make([]jobs.Observation, len(tabs))
	for i, t := range tabs {
		all[i] = obsOf[t.ID]
	}
	return tabs, all, nil
}

func (a *API) orderTabs(j *store.Job, tabs []webThread) []webThread {
	ids := make([]int64, len(tabs))
	byID := make(map[int64]webThread, len(tabs))
	for i, t := range tabs {
		ids[i] = t.ID
		byID[t.ID] = t
	}
	out := make([]webThread, 0, len(tabs))
	for _, id := range a.Svc.TabOrder(j, ids) {
		out = append(out, byID[id])
	}
	return out
}

func threadKey(j *store.Job, t *store.Thread) string {
	return strconv.FormatInt(j.ID, 10) + "/t" + strconv.FormatInt(t.ID, 10)
}

// threadParam reads ?thread=<id> (0 or absent: the tab the job shows).
func (a *API) threadParam(j *store.Job, r *http.Request) (*store.Thread, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("thread"))
	if raw == "" {
		raw = "0"
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		return nil, errors.New("thread must be a thread id")
	}
	return a.tab(j, id)
}

func (a *API) tab(j *store.Job, id int64) (*store.Thread, error) {
	if id != 0 {
		return a.Svc.LookupThread(j, id)
	}
	t, err := a.Svc.DefaultTab(j)
	if isNotFound(err) {
		return nil, jobs.Refuse("job %s has no tab", j.Slug)
	}
	return t, err
}

// jobThread is POST /api/job/thread: {"slug", "op": open | close | stop |
// retry | rename | restore | order, "id"?, "from"?, "name"?, "order"?}.
func (a *API) jobThread(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug  string  `json:"slug"`
		Op    string  `json:"op"`
		ID    int64   `json:"id"`
		From  int64   `json:"from"`
		Name  string  `json:"name"`
		Order []int64 `json:"order"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	j, err := a.Svc.Lookup(strings.TrimSpace(req.Slug))
	if err != nil {
		writeFailure(w, "thread", err)
		return
	}
	if req.Op == "open" {
		t, err := a.Svc.OpenThread(j, req.From, req.Name)
		if err != nil {
			writeThreadFailure(w, err)
			return
		}
		log.Printf("thread %s: opened %q (%d)", j.Slug, t.Name, t.ID)
		live := a.Svc.Tmux.HasSession(jobs.ThreadSessionName(j, t))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "thread": webThread{ID: t.ID, Name: t.Name, Live: live, StartedAt: t.StartedAt}})
		return
	}
	if req.Op == "restore" {
		t, err := a.Svc.RestoreThread(j)
		if err != nil {
			log.Printf("thread restore %s: refused: %v", j.Slug, err)
			writeThreadFailure(w, err)
			return
		}
		log.Printf("thread %s: restored %q (%d)", j.Slug, t.Name, t.ID)
		live := a.Svc.Tmux.HasSession(jobs.ThreadSessionName(j, t))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "thread": webThread{ID: t.ID, Name: t.Name, Live: live, StartedAt: t.StartedAt}})
		return
	}
	if req.Op == "order" {
		if err := a.Svc.SetTabOrder(j, req.Order); err != nil {
			writeThreadFailure(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	t, err := a.tab(j, req.ID)
	if err != nil {
		writeThreadFailure(w, err)
		return
	}
	name := t.Name
	switch req.Op {
	case "close":
		err = a.Svc.CloseThread(j, t)
	case "stop":
		err = a.Svc.StopThread(j, t)
	case "retry":
		err = a.Svc.RetryThread(j, t)
	case "rename":
		err = a.Svc.RenameThread(j, t, req.Name)
	default:
		writeError(w, http.StatusBadRequest, "op must be open, close, stop, retry, rename, restore or order")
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

func (a *API) tabAction(name string, f func(*store.Job, *store.Thread) error) http.HandlerFunc {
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
		t, err := a.tab(j, req.Thread)
		if err != nil {
			writeThreadFailure(w, err)
			return
		}
		if err := f(j, t); err != nil {
			log.Printf("%s %s (tab %d): refused: %v", name, j.Slug, req.Thread, err)
			writeFailure(w, name, err)
			return
		}
		log.Printf("%s %s (tab %d)", name, j.Slug, req.Thread)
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
