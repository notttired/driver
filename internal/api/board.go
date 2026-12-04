package api

import (
	"cmp"
	"net/http"
	"sort"
	"strings"
	"time"

	"driver/internal/jobs"
	"driver/internal/store"
)

// webBoard is GET /api/board (docs/API.md "Board").
type webBoard struct {
	Daemon     jobs.Status  `json:"daemon"`
	DaemonOK   bool         `json:"daemon_ok"`
	Projects   []webProject `json:"projects"`
	Project    string       `json:"project"`
	Threads    []webCard    `json:"threads"`
	Lanes      []webLane    `json:"lanes"`
	Columns    []string     `json:"columns"`
	Closed     int          `json:"closed"`
	Contract   int          `json:"contract"`
	Operator   string       `json:"operator"`
	DefaultDir string       `json:"default_dir"`
}

type webProject struct {
	Slug      string         `json:"slug"`
	Name      string         `json:"name"`
	Label     string         `json:"label,omitempty"`
	Color     string         `json:"color,omitempty"`
	Dir       string         `json:"dir"`
	Model     string         `json:"model,omitempty"`
	HasNotes  bool           `json:"has_notes"`
	Counts    map[string]int `json:"counts"`
	Attention bool           `json:"attention,omitempty"`
}

type webCard struct {
	ID         int64        `json:"id"`
	Name       string       `json:"name"`
	State      string       `json:"state"`
	Opened     bool         `json:"opened"`
	Outcome    string       `json:"outcome,omitempty"`
	Live       bool         `json:"live"`
	Pi         *jobs.PiInfo `json:"pi,omitempty"`
	Model      string       `json:"model,omitempty"`
	Color      string       `json:"color,omitempty"`
	StartedAt  int64        `json:"started_at,omitempty"`
	FinishedAt int64        `json:"finished_at,omitempty"`
	MTime      int64        `json:"mtime"`
	Archived   bool         `json:"archived,omitempty"`
	Attention  bool         `json:"attention,omitempty"`
	Retryable  bool         `json:"retryable,omitempty"`
	Lane       int64        `json:"lane,omitempty"`
	Issue      string       `json:"issue,omitempty"`
	PRs        []string     `json:"prs,omitempty"`
	From       int64        `json:"from,omitempty"`
}

type webLane struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// daemonOKWindow is how stale last_tick may be before the chrome shows the
// daemon as down.
const daemonOKWindow = 10

func (a *API) board(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	b, err := a.buildBoard(strings.TrimSpace(r.URL.Query().Get("project")))
	if err != nil {
		writeFailure(w, "board", err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *API) buildBoard(slug string) (*webBoard, error) {
	st := a.Svc.Store
	all, err := st.ListJobs()
	if err != nil {
		return nil, err
	}
	open, err := a.Svc.Projects()
	if err != nil {
		return nil, err
	}
	snap := a.Svc.Tmux.Snapshot()
	now := time.Now().Unix()
	ds := a.Daemon.Status()
	b := &webBoard{
		Daemon:     ds,
		DaemonOK:   ds.LastTick != 0 && now-ds.LastTick <= daemonOKWindow,
		Projects:   make([]webProject, 0, len(open)),
		Threads:    []webCard{},
		Lanes:      []webLane{},
		Columns:    jobs.Columns,
		Closed:     len(all) - len(open),
		Contract:   Contract,
		Operator:   a.Svc.Cfg.Operator,
		DefaultDir: a.Svc.Cfg.DefaultDir,
	}
	var view *store.Job
	for _, j := range open {
		if j.Slug == slug {
			view = j
		}
	}
	if view == nil && len(open) > 0 {
		view = open[0]
	}
	for _, j := range open {
		threads, err := st.ListThreads(j.ID)
		if err != nil {
			return nil, err
		}
		p := webProject{Slug: j.Slug, Name: j.DisplayName(), Label: j.Label, Color: j.Color, Dir: j.Dir, Model: j.Model, HasNotes: j.Notes != "",
			Counts: map[string]int{"draft": 0, "working": 0, "blocked": 0, "done": 0}}
		for _, t := range threads {
			if t.Archived() {
				continue
			}
			if t.LaneID == 0 {
				p.Counts[jobs.DisplayState(t)]++
			}
			p.Attention = p.Attention || t.AttentionAt != 0
		}
		b.Projects = append(b.Projects, p)
		if j != view {
			continue
		}
		b.Project = j.Slug
		if err := a.fillCards(b, j, threads, snap, now); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (a *API) fillCards(b *webBoard, j *store.Job, threads []*store.Thread, snap jobs.Liveness, now int64) error {
	st := a.Svc.Store
	order, err := st.CardOrder(j.ID)
	if err != nil {
		return err
	}
	lanes, err := st.ListLanesOf(j.ID)
	if err != nil {
		return err
	}
	if b.Columns, err = a.Svc.Columns(j); err != nil {
		return err
	}
	for _, l := range lanes {
		b.Lanes = append(b.Lanes, webLane{ID: l.ID, Name: l.Name})
	}
	// per column: members oldest first, then the stored order applied —
	// unlisted first, listed after
	byID := make(map[int64]*store.Thread, len(threads))
	members := map[string][]int64{}
	var archived []*store.Thread
	for _, t := range threads {
		if t.Archived() {
			archived = append(archived, t)
			continue
		}
		byID[t.ID] = t
		col := jobs.BoardColumn(t)
		members[col] = append(members[col], t.ID)
	}
	for _, col := range b.Columns {
		for _, id := range store.ApplyColumnOrder(members[col], order[col]) {
			b.Threads = append(b.Threads, a.card(j, byID[id], snap, now))
		}
	}
	sort.SliceStable(archived, func(i, k int) bool { return archived[i].ArchivedAt > archived[k].ArchivedAt })
	for _, t := range archived {
		b.Threads = append(b.Threads, a.card(j, t, snap, now))
	}
	return nil
}

func (a *API) card(j *store.Job, t *store.Thread, snap jobs.Liveness, now int64) webCard {
	c := webCard{
		ID: t.ID, Name: t.Name, State: jobs.DisplayState(t), Opened: t.State != "", Outcome: t.Outcome, Model: t.Model, Color: t.Color,
		StartedAt: t.StartedAt, FinishedAt: t.FinishedAt, MTime: t.UpdatedAt, Archived: t.Archived(),
		Attention: t.AttentionAt != 0, Lane: t.LaneID, Issue: t.IssueURL, PRs: t.PRURLs, From: t.OpenedFrom,
	}
	if !jobs.Live(t) {
		return c
	}
	c.Live = snap.Live(jobs.ThreadSessionName(j, t))
	status := a.Svc.Cfg.ReadThreadStatus(j, t)
	obs := jobs.ObserveThread(t.State, t.StartedAt, c.Live, status, now)
	c.Pi = obs.Pi
	if obs.State == "blocked" {
		if conv, err := a.conversations.recordOf(threadKey(j, t), t.PiSession); err == nil {
			c.Retryable = t.State == "blocked" && jobs.PlanThreadRetry(c.Live, status, conv)
			if msg, failed := conv.Failed(); failed {
				c.Pi.Error = cmp.Or(msg, "error")
			}
		}
	}
	return c
}
