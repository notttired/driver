package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"driver/internal/pi"
	"driver/internal/store"
	"driver/internal/util"
)

// ThreadSessionName is the tmux session a tab runs in: the one recorded,
// else the fresh name.
func ThreadSessionName(j *store.Job, t *store.Thread) string {
	if t.Tmux != "" {
		return t.Tmux
	}
	return freshThreadSession(j, t)
}

func freshThreadSession(j *store.Job, t *store.Thread) string {
	return fmt.Sprintf("%s-t%d", FreshSessionName(j), t.ID)
}

// ThreadDir is where a tab's session.jsonl / status.json live: the
// directory of its recorded session file, else <job dir>/t<id>.
func (c Config) ThreadDir(j *store.Job, t *store.Thread) string {
	if t.PiSession != "" {
		return filepath.Dir(t.PiSession)
	}
	return filepath.Join(c.FreshJobDir(j), fmt.Sprintf("t%d", t.ID))
}

func (s *Service) jobRoots(j *store.Job) []string {
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if threads, err := s.Store.ListThreads(j.ID); err == nil {
		for _, t := range threads {
			if t.PiSession != "" {
				add(rootOf(filepath.Dir(t.PiSession)))
			}
		}
	}
	add(s.Cfg.FreshJobDir(j))
	return out
}

func (s *Service) FirstTab(j *store.Job) (*store.Thread, error) {
	threads, err := s.OpenThreads(j)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(threads))
	for i, t := range threads {
		ids[i] = t.ID
	}
	for _, id := range s.TabOrder(j, ids) {
		for _, t := range threads {
			if t.ID == id {
				return t, nil
			}
		}
	}
	return nil, store.ErrNotFound
}

func (s *Service) DefaultTab(j *store.Job) (*store.Thread, error) {
	if t, err := s.FirstTab(j); err == nil || !errors.Is(err, store.ErrNotFound) {
		return t, err
	}
	if done := s.doneTabs(j); len(done) > 0 {
		ids := make([]int64, len(done))
		for i, t := range done {
			ids[i] = t.ID
		}
		first := s.TabOrder(j, ids)[0]
		for _, t := range done {
			if t.ID == first {
				return t, nil
			}
		}
	}
	if t := s.lastClosed(j); t != nil {
		return t, nil
	}
	return nil, store.ErrNotFound
}

func (s *Service) liveTab(j *store.Job) bool {
	threads, err := s.OpenThreads(j)
	if err != nil || !s.Tmux.Available() {
		return false
	}
	for _, t := range threads {
		if sess := ThreadSessionName(j, t); s.Tmux.HasSession(sess) && !s.Tmux.PaneDead(sess) {
			return true
		}
	}
	return false
}

// MaxThreadNameLen bounds a thread's name (in runes): a tab.
const MaxThreadNameLen = 60

// CleanThreadName normalises a thread's name as CleanName does; empty or
// longer than MaxThreadNameLen is a refusal.
func CleanThreadName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", Refuse("a thread needs a name")
	}
	if utf8.RuneCountInString(s) > MaxThreadNameLen {
		return "", fmt.Errorf("thread name is too long (max %d characters): %w", MaxThreadNameLen, ErrBadInput)
	}
	return s, nil
}

// LookupThread finds thread id on j; a thread of another job is not found.
func (s *Service) LookupThread(j *store.Job, id int64) (*store.Thread, error) {
	t, err := s.Store.GetThread(id)
	if err != nil {
		return nil, err
	}
	if t.JobID != j.ID {
		return nil, store.ErrNotFound
	}
	return t, nil
}

// OpenThreads lists j's threads whose pi has not been closed.
func (s *Service) OpenThreads(j *store.Job) ([]*store.Thread, error) {
	all, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, t := range all {
		if !t.Closed() {
			out = append(out, t)
		}
	}
	return out, nil
}

// OpenThread adds a thread to an open job: a copy of the conversation of
// thread `from` (0 = the first tab) up to its finished work — a turn still
// under way stays behind (pi.ForkSessionFinished) — with its own pi resumed
// on it in a tmux session of its own. The thread keeps the job's column
// until its pi reports.
func (s *Service) OpenThread(j *store.Job, from int64, name string) (*store.Thread, error) {
	name, err := CleanThreadName(name)
	if err != nil {
		return nil, err
	}
	if j.Archived() {
		return nil, Refuse("job %s is archived", j.ArchivedName)
	}
	if j.State == "" || j.State == "done" {
		return nil, Refuse("job %s is not open (%s) — a thread joins a running job", j.Slug, stage(j))
	}
	if j.Dir == "" || !util.IsDir(j.Dir) {
		return nil, Refuse("dir %q is gone", j.Dir)
	}
	piBin, err := s.resolveTools()
	if err != nil {
		return nil, err
	}
	var ft *store.Thread
	if from == 0 {
		ft, err = s.FirstTab(j)
	} else {
		ft, err = s.LookupThread(j, from)
	}
	if err != nil {
		return nil, err
	}
	return s.addThread(j, ft.PiSession, name, pi.ForkSessionFinished, piBin, ft)
}

func (s *Service) addThread(j *store.Job, src, name string, copySession func(src, dst string, now time.Time) error, piBin string, from *store.Thread) (*store.Thread, error) {
	root := s.jobRoots(j)[0]
	t := &store.Thread{JobID: j.ID, Name: name}
	if from != nil {
		t.OpenedFrom = from.ID
	}
	if _, err := s.Store.CreateThread(t); err != nil {
		return nil, err
	}
	tdir := filepath.Join(root, fmt.Sprintf("t%d", t.ID))
	sess := ""
	undo := func(err error) (*store.Thread, error) {
		if sess != "" {
			_ = s.Tmux.KillSession(sess)
		}
		_ = os.RemoveAll(tdir)
		_ = s.Store.DeleteKV(scanOffsetKey(threadKey(j, t)))
		if derr := s.Store.DeleteThread(t.ID); derr != nil {
			log.Printf("thread %s/%s: %v; and the half-made thread could not be removed: %v", j.Slug, name, err, derr)
		}
		return nil, err
	}
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		return undo(fmt.Errorf("mkdir %s: %w", tdir, err))
	}
	sessionFile := filepath.Join(tdir, "session.jsonl")
	if fi, err := os.Stat(src); err == nil && fi.Mode().IsRegular() {
		if err := copySession(src, sessionFile, time.Now()); err != nil {
			return undo(err)
		}
		if from != nil {
			if err := pi.AppendNote(sessionFile, pi.ForkType, forkNote(from, t, time.Now()), time.Now()); err != nil {
				return undo(err)
			}
		}
		// the copied conversation's links are the job's already: the
		// thread's scanner starts at its end
		if fi, err := os.Stat(sessionFile); err == nil {
			_ = s.Store.SetKV(scanOffsetKey(threadKey(j, t)), strconv.FormatInt(fi.Size(), 10))
		}
	}
	if piBin == "" {
		at, err := s.closeStamp(j)
		if err == nil {
			err = s.Store.UpdateThreadFields(t.ID, map[string]any{"pi_session": sessionFile, "closed_at": at})
		}
		if err != nil {
			return undo(err)
		}
		return s.Store.GetThread(t.ID)
	}
	sess = ThreadSessionName(j, t)
	if err := s.clearStaleSession(sess); err != nil {
		sess = ""
		return undo(Refuse("%v", err))
	}
	cmd := s.Cfg.ThreadLaunchCommand(j, t, piBin, sessionFile)
	if err := s.Tmux.NewSession(sess, j.Dir, fmt.Sprintf("%s-t%d", j.Slug, t.ID), j.Slug, cmd); err != nil {
		return undo(Refuse("%v", err))
	}
	if err := s.Store.UpdateThreadFields(t.ID, map[string]any{"pi_session": sessionFile, "tmux": sess, "started_at": time.Now().Unix()}); err != nil {
		return undo(err)
	}
	return s.Store.GetThread(t.ID)
}

// CloseThread ends a thread's pi (its tmux session is killed); the thread
// and its conversation stay with the job.
func (s *Service) CloseThread(j *store.Job, t *store.Thread) error {
	if cur, err := s.Store.GetThread(t.ID); err != nil {
		return err
	} else if cur.Closed() {
		return Refuse("thread %q is already closed", t.Name)
	}
	if open, err := s.OpenThreads(j); err != nil {
		return err
	} else if len(open) == 1 {
		return Refuse("job %s has one tab left — it stays", j.Slug)
	}
	return s.closeTab(j, t)
}

func (s *Service) closeTab(j *store.Job, t *store.Thread) error {
	if err := s.Tmux.KillSession(ThreadSessionName(j, t)); err != nil {
		return Refuse("%v", err)
	}
	at, err := s.closeStamp(j)
	if err != nil {
		return err
	}
	return s.Store.UpdateThreadFields(t.ID, map[string]any{"closed_at": at})
}

func (s *Service) closeStamp(j *store.Job) (int64, error) {
	all, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return 0, err
	}
	at := time.Now().Unix()
	for _, t := range all {
		if t.ClosedAt >= at {
			at = t.ClosedAt + 1
		}
	}
	return at, nil
}

func (s *Service) RestoreThread(j *store.Job) (*store.Thread, error) {
	if j.Archived() {
		return nil, Refuse("job %s is archived", j.ArchivedName)
	}
	if j.State == "" || j.State == "done" {
		return nil, Refuse("job %s is not open (%s) — a thread joins a running job", j.Slug, stage(j))
	}
	last := s.lastClosed(j)
	if last == nil {
		return nil, Refuse("job %s has no closed tab to bring back", j.Slug)
	}
	if err := s.reopen(j, last); err != nil {
		return nil, err
	}
	return s.Store.GetThread(last.ID)
}

func (s *Service) lastClosed(j *store.Job) *store.Thread {
	all, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return nil
	}
	var last *store.Thread
	for _, t := range all {
		if !t.Closed() {
			continue
		}
		if last == nil || t.ClosedAt > last.ClosedAt || (t.ClosedAt == last.ClosedAt && t.ID > last.ID) {
			last = t
		}
	}
	return last
}

func (s *Service) reopen(j *store.Job, t *store.Thread) error {
	if err := s.restartThread(j, t, false); err != nil {
		return err
	}
	return s.Store.UpdateThreadFields(t.ID, map[string]any{"closed_at": int64(0), "attention_at": int64(0)})
}

func doneTabsKey(j *store.Job) string {
	return "done-tabs:" + strconv.FormatInt(j.ID, 10)
}

func (s *Service) recordDoneTabs(j *store.Job) error {
	threads, err := s.OpenThreads(j)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(threads))
	for _, t := range threads {
		ids = append(ids, t.ID)
	}
	return s.setDoneTabs(j, ids)
}

func (s *Service) setDoneTabs(j *store.Job, ids []int64) error {
	if len(ids) == 0 {
		return s.Store.DeleteKV(doneTabsKey(j))
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return s.Store.SetKV(doneTabsKey(j), string(raw))
}

func (s *Service) doneTabs(j *store.Job) []*store.Thread {
	var ids []int64
	if raw, err := s.Store.GetKV(doneTabsKey(j)); err == nil {
		_ = json.Unmarshal([]byte(raw), &ids)
	}
	out := []*store.Thread{}
	for _, id := range ids {
		if t, err := s.LookupThread(j, id); err == nil && t.Closed() {
			out = append(out, t)
		}
	}
	return out
}

func (s *Service) workingTabs(j *store.Job) ([]*store.Thread, error) {
	threads, err := s.OpenThreads(j)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	var out []*store.Thread
	for _, t := range threads {
		sess := ThreadSessionName(j, t)
		live := s.Tmux.HasSession(sess) && !s.Tmux.PaneDead(sess)
		if ObserveThread(j.State, t.StartedAt, live, s.Cfg.ReadThreadStatus(j, t), now).State == "working" {
			out = append(out, t)
		}
	}
	return out, nil
}

func tabOrderKey(j *store.Job) string {
	return "tab-order:" + strconv.FormatInt(j.ID, 10)
}

func (s *Service) SetTabOrder(j *store.Job, ids []int64) error {
	all, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return err
	}
	known := map[int64]bool{}
	for _, t := range all {
		known[t.ID] = true
	}
	order := []int64{}
	for _, id := range ids {
		if known[id] {
			known[id] = false
			order = append(order, id)
		}
	}
	raw, err := json.Marshal(order)
	if err != nil {
		return err
	}
	return s.Store.SetKV(tabOrderKey(j), string(raw))
}

func (s *Service) TabOrder(j *store.Job, tabs []int64) []int64 {
	open := make(map[int64]bool, len(tabs))
	for _, id := range tabs {
		open[id] = true
	}
	out := make([]int64, 0, len(tabs))
	for _, id := range s.placedTabs(j, tabs) {
		if open[id] {
			out = append(out, id)
		}
	}
	return out
}

func (s *Service) placedTabs(j *store.Job, tabs []int64) []int64 {
	var saved []int64
	if raw, err := s.Store.GetKV(tabOrderKey(j)); err == nil {
		_ = json.Unmarshal([]byte(raw), &saved)
	}
	seen := make(map[int64]bool, len(saved)+len(tabs))
	out := make([]int64, 0, len(saved)+len(tabs))
	for _, id := range append(saved, tabs...) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// StopThread sends Escape to the thread's pane.
func (s *Service) StopThread(j *store.Job, t *store.Thread) error {
	sess := ThreadSessionName(j, t)
	if t.Closed() || !s.Tmux.HasSession(sess) || s.Tmux.PaneDead(sess) {
		return Refuse("thread %q has no live session", t.Name)
	}
	if err := s.Tmux.SendEscape(sess); err != nil {
		return Refuse("%v", err)
	}
	return nil
}

func (s *Service) SetWork(t *store.Thread, op, raw string) (*store.Thread, error) {
	issue, prs := t.IssueURL, append([]string(nil), t.PRURLs...)
	link := LinkURL(raw)
	if op != "show" && !(op == "issue" && strings.TrimSpace(raw) == "") && !ValidLinkURL(link) {
		return nil, fmt.Errorf("%q is not an http(s) link: %w", util.OneLine(raw, 60), ErrBadInput)
	}
	switch op {
	case "show":
		return t, nil
	case "issue":
		issue = ""
		if strings.TrimSpace(raw) != "" {
			issue = link
		}
	case "add_pr":
		if !slices.Contains(prs, link) {
			prs = append(prs, link)
		}
	case "remove_pr":
		i := slices.Index(prs, link)
		if i < 0 {
			return nil, Refuse("%s is not one of this tab's PRs", link)
		}
		prs = slices.Delete(prs, i, i+1)
	default:
		return nil, fmt.Errorf("op must be show, issue, add_pr or remove_pr: %w", ErrBadInput)
	}
	if err := s.Store.SetThreadWork(t.ID, issue, prs); err != nil {
		return nil, err
	}
	return s.Store.GetThread(t.ID)
}

// RenameThread gives the thread a new name (its tab).
func (s *Service) RenameThread(j *store.Job, t *store.Thread, name string) error {
	name, err := CleanThreadName(name)
	if err != nil {
		return err
	}
	return s.Store.UpdateThreadFields(t.ID, map[string]any{"name": name})
}

// RetryThread is Retry for a thread whose pi gave up or died.
func (s *Service) RetryThread(j *store.Job, t *store.Thread) error {
	if t.Closed() {
		return Refuse("thread %q is closed", t.Name)
	}
	sess := ThreadSessionName(j, t)
	live := s.Tmux.HasSession(sess) && !s.Tmux.PaneDead(sess)
	st := s.Cfg.ReadThreadStatus(j, t)
	conv, err := pi.ReadConversation(t.PiSession)
	if err != nil {
		return err
	}
	if ObserveThread(j.State, t.StartedAt, live, st, time.Now().Unix()).State != "blocked" {
		return Refuse("thread %q is not waiting", t.Name)
	}
	switch planRetry(live, st, conv) {
	case RetryContinue:
		if err := s.Tmux.SendLine(sess, "continue"); err != nil {
			return Refuse("%v", err)
		}
		return nil
	case RetryRestart:
		return s.restartThread(j, t, false)
	case RetryResume:
		if err := s.restartThread(j, t, true); err != nil {
			return err
		}
		return s.resumed(j)
	}
	return Refuse("thread %q has nothing to retry: its pi is up and its last turn did not fail", t.Name)
}

func (s *Service) resumed(j *store.Job) error {
	cur, err := s.Store.GetJobByID(j.ID)
	if err != nil {
		return err
	}
	if cur.State != "blocked" {
		return nil
	}
	if _, err := s.Store.UpdateJobFields(cur.ID, cur.Rev, map[string]any{"state": "working", "attention_at": int64(0)}); err != nil {
		return mapStoreErr(err)
	}
	if _, err := s.Store.AppendToColumn("working", cur.ID); err != nil {
		log.Printf("retry %s: board order: %v", cur.Slug, err)
	}
	return nil
}

func (s *Service) restartThread(j *store.Job, t *store.Thread, resume bool) error {
	if j.Dir == "" || !util.IsDir(j.Dir) {
		return Refuse("dir %q is gone", j.Dir)
	}
	piBin, err := s.resolveTools()
	if err != nil {
		return err
	}
	if old := ThreadSessionName(j, t); s.Tmux.HasSession(old) {
		if err := s.Tmux.KillSession(old); err != nil {
			return Refuse("%v", err)
		}
	}
	sess := freshThreadSession(j, t)
	if err := s.clearStaleSession(sess); err != nil {
		return Refuse("%v", err)
	}
	tdir := s.Cfg.ThreadDir(j, t)
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", tdir, err)
	}
	_ = os.Remove(filepath.Join(tdir, "status.json"))
	sessionFile := filepath.Join(tdir, "session.jsonl")
	if fi, err := os.Stat(t.PiSession); t.PiSession != "" && err == nil && fi.Mode().IsRegular() {
		sessionFile = t.PiSession
	}
	var prompt []string
	if resume {
		prompt = []string{"continue"}
	}
	cmd := s.Cfg.ThreadLaunchCommand(j, t, piBin, sessionFile, prompt...)
	if err := s.Tmux.NewSession(sess, j.Dir, fmt.Sprintf("%s-t%d", j.Slug, t.ID), j.Slug, cmd); err != nil {
		_ = s.Tmux.KillSession(sess)
		return Refuse("%v", err)
	}
	return s.Store.UpdateThreadFields(t.ID, map[string]any{"tmux": sess, "pi_session": sessionFile, "started_at": time.Now().Unix()})
}

// closeThreads ends every open thread of j (DONE); their rows stay.
func (s *Service) closeThreads(j *store.Job) error {
	threads, err := s.OpenThreads(j)
	if err != nil {
		return err
	}
	for _, t := range threads {
		if err := s.closeTab(j, t); err != nil {
			return err
		}
	}
	return nil
}

// dropThreads ends and forgets every thread of j (cancel): the job starts
// over, and so does its thread list. Their dirs stay with the job dir.
func (s *Service) dropThreads(j *store.Job) error {
	threads, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return err
	}
	for _, t := range threads {
		if !t.Closed() {
			if err := s.Tmux.KillSession(ThreadSessionName(j, t)); err != nil {
				return Refuse("%v", err)
			}
		}
		_ = s.Store.DeleteKV(scanOffsetKey(threadKey(j, t)))
		_ = s.Store.DeleteKV(scanPendingKey(threadKey(j, t)))
	}
	_ = s.Store.DeleteKV(tabOrderKey(j))
	_ = s.Store.DeleteKV(doneTabsKey(j))
	return s.Store.DeleteThreads(j.ID)
}

// renameThreadSessions moves every live thread session to the job's new
// slug (Rename).
func (s *Service) renameThreadSessions(old, renamed *store.Job) error {
	threads, err := s.OpenThreads(renamed)
	if err != nil {
		return err
	}
	for _, t := range threads {
		from, to := ThreadSessionName(old, t), freshThreadSession(renamed, t)
		if from == to || !s.Tmux.HasSession(from) {
			continue
		}
		if err := s.Tmux.RenameSession(from, to, renamed.Slug); err != nil {
			return err
		}
		if err := s.Store.UpdateThreadFields(t.ID, map[string]any{"tmux": to}); err != nil {
			return err
		}
	}
	return nil
}

// LookupThreadDir resolves a DRIVER_JOB_DIR to its job and tab.
func (s *Service) LookupThreadDir(dir string) (*store.Job, *store.Thread, error) {
	all, err := s.Store.ListJobs()
	if err != nil {
		return nil, nil, err
	}
	dir = filepath.Clean(dir)
	for _, j := range all {
		threads, err := s.Store.ListThreads(j.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range threads {
			if s.Cfg.ThreadDir(j, t) == dir {
				return j, t, nil
			}
		}
	}
	return nil, nil, store.ErrNotFound
}
