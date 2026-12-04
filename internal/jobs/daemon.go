package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"driver/internal/store"
	"driver/internal/util"
)

// TickInterval is the daemon's cadence.
const TickInterval = 2 * time.Second

// Status is the heartbeat (<home>/daemon.json and the board's `daemon`).
type Status struct {
	PID       int    `json:"pid"`
	StartedAt int64  `json:"started_at"`
	LastTick  int64  `json:"last_tick"`
	Live      int    `json:"live"` // threads with a live tmux session
	LastError string `json:"last_error,omitempty"`
}

// Daemon is the tick loop: state derivation (for every thread with a pi, in
// every open project: ready, working, blocked) with the one-tick blocked
// hold, and notifications.
type Daemon struct {
	svc    *Service
	status atomic.Pointer[Status]

	tickN       int
	hold        map[string]int    // thread key → tick the current hold began
	elsewhere   map[string]string // thread key → a session path pi reported outside its dir, logged once
	goneAtStart map[string]bool   // thread key → its pi was not live on the first tick
	up          map[string]bool
	reason      map[string]string

	Banner    func(Notice)
	mu        sync.Mutex
	listeners map[chan Notice]struct{}
}

type Notice struct {
	Slug   string `json:"slug"`
	Thread int64  `json:"thread"`
	Title  string `json:"title"`
	Body   string `json:"body"`
}

// NewDaemon builds a Daemon over svc.
func NewDaemon(svc *Service) *Daemon {
	d := &Daemon{
		svc:         svc,
		hold:        map[string]int{},
		elsewhere:   map[string]string{},
		goneAtStart: map[string]bool{},
		up:          map[string]bool{},
		reason:      map[string]string{},
		listeners:   map[chan Notice]struct{}{},
	}
	d.Banner = d.banner
	st := Status{PID: os.Getpid(), StartedAt: time.Now().Unix()}
	d.status.Store(&st)
	return d
}

// Status returns the latest heartbeat.
func (d *Daemon) Status() Status { return *d.status.Load() }

// Run ticks every TickInterval until ctx is cancelled. The heartbeat file is
// written before the first tick so a board loaded immediately sees a pid.
func (d *Daemon) Run(ctx context.Context) {
	d.writeHeartbeat()
	t := time.NewTicker(TickInterval)
	defer t.Stop()
	for {
		d.runTick()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (d *Daemon) runTick() {
	live, err := d.tick()
	st := *d.status.Load()
	st.LastTick, st.Live, st.LastError = time.Now().Unix(), live, ""
	if err != nil {
		st.LastError = err.Error()
		log.Printf("tick error: %v", err)
	}
	d.status.Store(&st)
	d.writeHeartbeat()
}

func (d *Daemon) writeHeartbeat() {
	data, err := json.Marshal(d.Status())
	if err != nil {
		return
	}
	if err := os.MkdirAll(d.svc.Cfg.Home, 0o755); err == nil {
		_ = util.AtomicWrite(d.svc.Cfg.DaemonFile(), data, 0o644)
	}
}

// tick is one pass; each concern is independent and the first error is
// reported through the heartbeat without stopping the others.
func (d *Daemon) tick() (live int, firstErr error) {
	d.tickN++
	note := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	projects, err := d.svc.Projects()
	if err != nil {
		return 0, err
	}
	open := map[int64][]*store.Thread{}
	for _, j := range projects {
		threads, err := d.svc.Store.ListThreads(j.ID)
		if err != nil {
			note(err)
			continue
		}
		for _, t := range threads {
			if Live(t) {
				open[j.ID] = append(open[j.ID], t)
			}
		}
	}
	snap := d.svc.Tmux.Snapshot()
	now := time.Now().Unix()
	seen := map[string]bool{}
	for _, j := range projects {
		for _, t := range open[j.ID] {
			key := threadKey(j, t)
			seen[key] = true
			up := snap.Live(ThreadSessionName(j, t))
			if up {
				live++
			} else if d.tickN == 1 {
				d.goneAtStart[key] = true
			}
			st := d.svc.Cfg.ReadThreadStatus(j, t)
			if st != nil {
				note(d.followThreadSession(j, t, st.Session))
			}
			note(d.settle(j, t, ObserveThread(t.State, t.StartedAt, up, st, now), now))
			if d.goneAtStart[key] && d.tickN > 1 {
				delete(d.goneAtStart, key)
				if up {
					continue
				}
				if err := d.svc.RetryThread(j, t); err != nil {
					log.Printf("%s · %s: not brought back: %v", j.Slug, t.Name, err)
				} else {
					log.Printf("%s · %s: brought back — its pi was gone when driver started", j.Slug, t.Name)
				}
			}
		}
	}
	archived, err := d.svc.ArchiveStale(now)
	note(err)
	for _, name := range archived {
		log.Printf("%s: archived — done for a day", name)
	}
	for _, keys := range []map[string]bool{d.goneAtStart, d.up} {
		for key := range keys {
			if !seen[key] {
				delete(keys, key)
			}
		}
	}
	for key := range d.hold {
		if !seen[key] {
			delete(d.hold, key)
		}
	}
	for _, keys := range []map[string]string{d.elsewhere, d.reason} {
		for key := range keys {
			if !seen[key] {
				delete(keys, key)
			}
		}
	}
	return live, firstErr
}

func (d *Daemon) settle(j *store.Job, t *store.Thread, obs Observation, now int64) error {
	key := threadKey(j, t)
	state, hold := holdBlocked(t.State, obs.State, d.hold[key], d.tickN)
	if hold == 0 {
		delete(d.hold, key)
	} else {
		d.hold[key] = hold
	}
	reason := ""
	if obs.Pi != nil {
		reason = obs.Pi.Reason
	}
	watched, was := d.up[key], d.reason[key]
	if obs.State != "blocked" {
		d.up[key] = true
	}
	if state == "blocked" {
		d.reason[key] = reason
	} else {
		delete(d.reason, key)
	}
	notice := Notice{Slug: j.Slug, Thread: t.ID, Title: ThreadPiName(j, t), Body: reason}
	if state == t.State {
		if state == "blocked" && reason == "exited" && was != "" && was != "exited" && d.waiting(t) {
			d.Notify(notice)
		}
		return nil
	}
	tr := classify(t.State, state, reason)
	fields := map[string]any{}
	if tr.attention > 0 {
		fields["attention_at"] = now
	} else if tr.attention < 0 && t.AttentionAt != 0 {
		fields["attention_at"] = int64(0)
	}
	if cur, err := d.svc.Store.GetJobByID(j.ID); err != nil || cur.Closed() {
		return nil
	}
	moved, err := d.svc.Store.MoveThreadState(t.ID, t.State, state, fields)
	if err != nil {
		return fmt.Errorf("%s · %s: write state %s: %w", j.Slug, t.Name, state, err)
	}
	if !moved {
		return nil
	}
	log.Printf("%s · %s: %s → %s%s", j.Slug, t.Name, t.State, state, reasonSuffix(reason))
	if tr.enters != "" {
		// the columns read in arrival order: the newcomer goes
		// to the end (a drag that already placed it is left alone)
		if _, err := d.svc.Store.AppendCard(j.ID, tr.enters, t.ID); err != nil {
			return fmt.Errorf("%s · %s: board order: %w", j.Slug, t.Name, err)
		}
	}
	t.State = state
	if tr.attention > 0 && watched {
		d.Notify(notice)
	}
	return nil
}

func (d *Daemon) waiting(t *store.Thread) bool {
	cur, err := d.svc.Store.GetThread(t.ID)
	if err != nil || cur.State != "blocked" || cur.Archived() {
		return false
	}
	j, err := d.svc.Store.GetJobByID(cur.JobID)
	return err == nil && !j.Closed()
}

func (d *Daemon) Notify(n Notice) {
	if !d.svc.Cfg.Notify {
		return
	}
	d.mu.Lock()
	heard := len(d.listeners) > 0
	for l := range d.listeners {
		select {
		case l <- n:
		default:
		}
	}
	d.mu.Unlock()
	if !heard {
		log.Printf("notice %s — %s (banner)", n.Title, n.Body)
		d.Banner(n)
		return
	}
	log.Printf("notice %s — %s (app)", n.Title, n.Body)
}

func (d *Daemon) Listen(ctx context.Context) []Notice {
	l := make(chan Notice, 16)
	d.mu.Lock()
	d.listeners[l] = struct{}{}
	d.mu.Unlock()
	out := []Notice{}
	select {
	case <-ctx.Done():
	case n := <-l:
		out = append(out, n)
	}
	d.mu.Lock()
	delete(d.listeners, l)
	d.mu.Unlock()
	for {
		select {
		case n := <-l:
			out = append(out, n)
		default:
			return out
		}
	}
}

func (d *Daemon) Listening() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.listeners) > 0
}

// transition is what a stored-state change means for the board beyond the
// state itself.
type transition struct {
	enters    string // the column the card moves into; "" when it stays put
	attention int    // +1: ring on — it turned blocked on its own; -1: ring off — it left blocked; 0: as is
}

// classify reads a state change prev → next (reason: why the board calls it
// blocked). A card turning blocked gets the ring unless the reason is
// "aborted" — an interrupt the operator sent (Escape in the pane, STOP, the
// working → blocked drag), so they already know.
func classify(prev, next, reason string) transition {
	t := transition{}
	if pc, nc := displayOf(prev), displayOf(next); pc != nc {
		t.enters = nc
	}
	switch {
	case next == "blocked" && prev != "blocked":
		if reason != "aborted" {
			t.attention = 1
		}
	case prev == "blocked" && next != "blocked":
		t.attention = -1
	}
	return t
}

func reasonSuffix(reason string) string {
	if reason == "" {
		return ""
	}
	return " (" + reason + ")"
}

// banner posts a macOS notification through osascript: the daemon's own,
// for when no app is listening. Fire-and-forget: a failure is logged, never
// fatal — the board is the durable signal.
func (d *Daemon) banner(n Notice) {
	msg := fmt.Sprintf("driver ⚑ %s — %s", n.Title, n.Body)
	script := fmt.Sprintf("display notification %s with title %s", appleScriptString(util.OneLine(msg, 120)), appleScriptString("driver"))
	go func() {
		if out, err := exec.Command("osascript", "-e", script).CombinedOutput(); err != nil {
			log.Printf("osascript notify failed: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}()
}

// appleScriptString quotes s as an AppleScript string literal.
func appleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// followThreadSession keeps a tab's pi_session on the file pi is writing. pi can leave
// the file it was launched on without leaving the job: its /fork (a new
// session holding the branch up to the chosen message) and /new both create
// `<timestamp>_<id>.jsonl` beside it, and /resume switches to any file;
// status.json's `session` names the current one. When that is another regular
// file in the tab's dir the tab follows it: pi_session moves — the record,
// reactivate and fork all read it — and t carries the new path for the rest
// of the tick. A file
// outside the tab's dir is not followed (the tab's dir IS pi_session's
// directory) and is logged once; a path pi has not written yet (a /new
// before its first message) is left for a later tick.
func (d *Daemon) followThreadSession(j *store.Job, t *store.Thread, session string) error {
	_, err := d.follow(threadKey(j, t), j.Slug+" · "+t.Name, t.PiSession, d.svc.Cfg.ThreadDir(j, t), session, func(path string) error {
		if err := d.svc.Store.UpdateThreadFields(t.ID, map[string]any{"pi_session": path}); err != nil {
			return err
		}
		t.PiSession = path
		return nil
	})
	if err != nil {
		return fmt.Errorf("%s · %s: follow session %s: %w", j.Slug, t.Name, filepath.Base(session), err)
	}
	return nil
}

func (d *Daemon) follow(key, who, current, dir, session string, move func(path string) error) (bool, error) {
	if session == "" {
		return false, nil
	}
	path := filepath.Clean(session)
	if path == current {
		return false, nil
	}
	if filepath.Dir(path) != dir {
		if d.elsewhere[key] != path {
			d.elsewhere[key] = path
			log.Printf("%s: pi is on %s, outside its dir: not followed", who, path)
		}
		return false, nil
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false, nil
	}
	was := "nothing"
	if current != "" {
		if old, err := os.Stat(current); err == nil && os.SameFile(old, fi) {
			return false, nil // the same file under another spelling
		}
		was = filepath.Base(current)
	}
	if err := move(path); err != nil {
		return false, err
	}
	log.Printf("%s: pi moved to %s (was %s)", who, filepath.Base(path), was)
	delete(d.elsewhere, key)
	return true, nil
}
