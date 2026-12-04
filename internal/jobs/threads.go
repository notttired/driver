package jobs

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"driver/internal/pi"
	"driver/internal/store"
	"driver/internal/util"
)

// threadKey names one thread for the daemon's bookkeeping: "<job id>/t<thread id>".
func threadKey(j *store.Job, t *store.Thread) string { return fmt.Sprintf("%d/t%d", j.ID, t.ID) }

// ThreadSessionName is the tmux session a thread runs in: the one recorded,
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

// ThreadDir is where a thread's session.jsonl / status.json live: the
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

func Live(t *store.Thread) bool {
	return !t.Archived() && (t.State == "ready" || t.State == "working" || t.State == "blocked")
}

// DisplayState maps a thread's stored state onto the column the board shows
// it in: not started and open-but-unbriefed are both drafts.
func DisplayState(t *store.Thread) string { return displayOf(t.State) }

func displayOf(state string) string {
	switch state {
	case "working", "blocked", "done":
		return state
	}
	return "draft"
}

// BoardColumn is the column a card sits in: the column of your own it was
// parked in, else the one its state names.
func BoardColumn(t *store.Thread) string {
	if t.LaneID != 0 {
		return store.LaneColumn(t.LaneID)
	}
	return DisplayState(t)
}

func stage(t *store.Thread) string {
	switch t.State {
	case "":
		return "not started"
	case "ready":
		return "open, waiting for its first message"
	}
	return t.State
}

func openProject(j *store.Job) error {
	if j.Closed() {
		return Refuse("project %s is closed — reopen it first", j.Slug)
	}
	return nil
}

func (s *Service) liveSession(j *store.Job, t *store.Thread) bool {
	sess := ThreadSessionName(j, t)
	return s.Tmux.Available() && s.Tmux.HasSession(sess) && !s.Tmux.PaneDead(sess)
}

// MaxThreadNameLen bounds a thread's name (in runes): a card's title.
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

// LookupThread finds thread id on j; a thread of another project is not found.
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

func (s *Service) NewThread(j *store.Job, name, model string) (*store.Thread, error) {
	if err := openProject(j); err != nil {
		return nil, err
	}
	name, err := s.threadName(j, name)
	if err != nil {
		return nil, err
	}
	t, err := s.addThread(j, &store.Thread{Name: name, Model: strings.TrimSpace(model), State: "ready"}, nil, true)
	if err != nil {
		return nil, err
	}
	s.arrive(j, t, "draft")
	return t, nil
}

func (s *Service) addThread(j *store.Job, t *store.Thread, from *store.Thread, launch bool) (*store.Thread, error) {
	piBin := ""
	if launch {
		if j.Dir == "" || !util.IsDir(j.Dir) {
			return nil, Refuse("dir %q is gone", j.Dir)
		}
		var err error
		if piBin, err = s.resolveTools(); err != nil {
			return nil, err
		}
	}
	root := s.jobRoots(j)[0]
	t.JobID = j.ID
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
		if derr := s.Store.DeleteThread(t.ID); derr != nil {
			log.Printf("thread %s/%s: %v; and the half-made thread could not be removed: %v", j.Slug, t.Name, err, derr)
		}
		return nil, err
	}
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		return undo(fmt.Errorf("mkdir %s: %w", tdir, err))
	}
	sessionFile := filepath.Join(tdir, "session.jsonl")
	fields := map[string]any{"pi_session": sessionFile}
	if from != nil {
		if fi, err := os.Stat(from.PiSession); err == nil && fi.Mode().IsRegular() {
			if err := pi.ForkSessionFinished(from.PiSession, sessionFile, time.Now()); err != nil {
				return undo(err)
			}
			if err := pi.AppendNote(sessionFile, pi.ForkType, forkNote(from, t, time.Now()), time.Now()); err != nil {
				return undo(err)
			}
		}
	}
	if launch {
		sess = freshThreadSession(j, t)
		if err := s.clearStaleSession(sess); err != nil {
			sess = ""
			return undo(Refuse("%v", err))
		}
		cmd := s.Cfg.ThreadLaunchCommand(j, t, piBin, sessionFile)
		if err := s.Tmux.NewSession(sess, j.Dir, fmt.Sprintf("%s-t%d", j.Slug, t.ID), j.Slug, cmd); err != nil {
			return undo(Refuse("%v", err))
		}
		fields["tmux"], fields["started_at"] = sess, time.Now().Unix()
	}
	if err := s.Store.UpdateThreadFields(t.ID, fields); err != nil {
		return undo(err)
	}
	return s.Store.GetThread(t.ID)
}

// StartThread opens pi on a thread that is not started (one cancelled back
// to a draft): a fresh conversation, the earlier one kept under a dated name.
func (s *Service) StartThread(j *store.Job, t *store.Thread) error {
	if err := openProject(j); err != nil {
		return err
	}
	if t.Archived() {
		return Refuse("thread %q is archived", t.Name)
	}
	if t.State == "ready" {
		return Refuse("thread %q is already open — brief it in its pane", t.Name)
	}
	if t.State != "" {
		return Refuse("thread %q is not a draft (%s)", t.Name, stage(t))
	}
	if j.Dir == "" || !util.IsDir(j.Dir) {
		return Refuse("dir %q is not an existing directory", j.Dir)
	}
	piBin, err := s.resolveTools()
	if err != nil {
		return err
	}
	sess := freshThreadSession(j, t)
	if err := s.clearStaleSession(sess); err != nil {
		return Refuse("%v", err)
	}
	tdir := s.Cfg.ThreadDir(j, t)
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", tdir, err)
	}
	sessionFile := filepath.Join(tdir, "session.jsonl")
	if _, err := os.Stat(sessionFile); err == nil {
		_ = os.Rename(sessionFile, filepath.Join(tdir, fmt.Sprintf("session-%d.jsonl", time.Now().Unix())))
	}
	_ = os.Remove(filepath.Join(tdir, "status.json"))
	cmd := s.Cfg.ThreadLaunchCommand(j, t, piBin, sessionFile)
	if err := s.Tmux.NewSession(sess, j.Dir, fmt.Sprintf("%s-t%d", j.Slug, t.ID), j.Slug, cmd); err != nil {
		_ = s.Tmux.KillSession(sess)
		return Refuse("%v", err)
	}
	return s.Store.UpdateThreadFields(t.ID, map[string]any{
		"tmux": sess, "pi_session": sessionFile, "started_at": time.Now().Unix(),
		"state": "ready", "outcome": "", "finished_at": int64(0), "attention_at": int64(0),
	})
}

func (s *Service) SetThreadModel(t *store.Thread, model string) error {
	if t.State != "" {
		return Refuse("thread %q is %s — its model is set before it starts", t.Name, stage(t))
	}
	return s.Store.UpdateThreadFields(t.ID, map[string]any{"model": strings.TrimSpace(model)})
}

// StopThread sends Escape to the thread's pane; the next tick reads pi idle
// and writes blocked.
func (s *Service) StopThread(j *store.Job, t *store.Thread) error {
	if !s.liveSession(j, t) {
		return Refuse("thread %q has no live session", t.Name)
	}
	if err := s.Tmux.SendEscape(ThreadSessionName(j, t)); err != nil {
		return Refuse("%v", err)
	}
	return nil
}

// DoneThread finishes a thread: its pi is closed and its card goes to DONE,
// out of any column of your own it was parked in.
func (s *Service) DoneThread(j *store.Job, t *store.Thread) error {
	if t.Archived() {
		return Refuse("thread %q is archived", t.Name)
	}
	if t.State == "" || t.State == "done" {
		return Refuse("thread %q is %s", t.Name, stage(t))
	}
	if err := s.killSession(j, t); err != nil {
		return err
	}
	if err := s.Store.UpdateThreadFields(t.ID, map[string]any{
		"state": "done", "attention_at": int64(0), "outcome": "accepted", "finished_at": time.Now().Unix(), "lane_id": int64(0),
	}); err != nil {
		return err
	}
	s.arrive(j, t, "done")
	return nil
}

func (s *Service) arrive(j *store.Job, t *store.Thread, column string) {
	if _, err := s.Store.AppendCard(j.ID, column, t.ID); err != nil {
		log.Printf("%s · %s: board order: %v", j.Slug, t.Name, err)
	}
}

// KillThread cancels a thread: its pi is closed and it goes back to not
// started. Its conversation stays on disk; a later start begins a fresh one.
func (s *Service) KillThread(j *store.Job, t *store.Thread) error {
	if t.Archived() {
		return Refuse("thread %q is archived", t.Name)
	}
	if t.State == "" {
		return Refuse("thread %q is not started", t.Name)
	}
	if err := s.killSession(j, t); err != nil {
		return err
	}
	if err := s.Store.UpdateThreadFields(t.ID, map[string]any{
		"state": "", "attention_at": int64(0), "tmux": "", "started_at": int64(0), "finished_at": int64(0), "outcome": "",
	}); err != nil {
		return err
	}
	s.arrive(j, t, "draft")
	return nil
}

func (s *Service) killSession(j *store.Job, t *store.Thread) error {
	sess := ThreadSessionName(j, t)
	if s.Tmux.Available() && s.Tmux.HasSession(sess) {
		if err := s.Tmux.KillSession(sess); err != nil {
			return Refuse("%v", err)
		}
	}
	return nil
}

// ReactivateThread starts a done thread's pi again on its conversation, at
// its prompt; the card arrives last in WORKING.
func (s *Service) ReactivateThread(j *store.Job, t *store.Thread) error {
	if err := openProject(j); err != nil {
		return err
	}
	if t.Archived() {
		return Refuse("thread %q is archived — unarchive it first", t.Name)
	}
	if t.State != "done" {
		return Refuse("thread %q is not done (%s)", t.Name, stage(t))
	}
	if err := s.restartThread(j, t, false); err != nil {
		return err
	}
	if err := s.Store.UpdateThreadFields(t.ID, map[string]any{
		"state": "working", "outcome": "", "finished_at": int64(0), "attention_at": int64(0),
	}); err != nil {
		return fmt.Errorf("thread %q is up but the state write failed: %w", t.Name, err)
	}
	s.arrive(j, t, "working")
	return nil
}

// RetryThread is for a waiting thread that did not stop for the operator:
// pi up on a failed turn is told to continue; a pi that exited is started
// again on its conversation, continuing the turn it died in.
func (s *Service) RetryThread(j *store.Job, t *store.Thread) error {
	if err := openProject(j); err != nil {
		return err
	}
	if !Live(t) {
		return Refuse("thread %q is %s", t.Name, stage(t))
	}
	sess := ThreadSessionName(j, t)
	live := s.liveSession(j, t)
	st := s.Cfg.ReadThreadStatus(j, t)
	conv, err := pi.ReadConversation(t.PiSession)
	if err != nil {
		return err
	}
	if ObserveThread(t.State, t.StartedAt, live, st, time.Now().Unix()).State != "blocked" {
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
		moved, err := s.Store.MoveThreadState(t.ID, "blocked", "working", map[string]any{"attention_at": int64(0)})
		if err != nil || !moved {
			return err
		}
		s.arrive(j, t, "working")
		return nil
	}
	return Refuse("thread %q has nothing to retry: its pi is up and its last turn did not fail", t.Name)
}

func (s *Service) restartThread(j *store.Job, t *store.Thread, resume bool) error {
	if j.Dir == "" || !util.IsDir(j.Dir) {
		return Refuse("dir %q is gone", j.Dir)
	}
	piBin, err := s.resolveTools()
	if err != nil {
		return err
	}
	if err := s.killSession(j, t); err != nil {
		return err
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

// ArchiveThread moves a done thread into its board's archive drawer.
func (s *Service) ArchiveThread(j *store.Job, t *store.Thread) error {
	if t.Archived() {
		return Refuse("thread %q is already archived", t.Name)
	}
	if t.State != "done" {
		return Refuse("thread %q is not done (%s)", t.Name, stage(t))
	}
	if s.liveSession(j, t) {
		return Refuse("thread %q still has a live tmux session", t.Name)
	}
	_ = s.killSession(j, t)
	if err := s.Store.UpdateThreadFields(t.ID, map[string]any{"archived_at": time.Now().Unix()}); err != nil {
		return err
	}
	return s.Store.RemoveCard(j.ID, t.ID)
}

// UnarchiveThread puts an archived thread back in DONE.
func (s *Service) UnarchiveThread(j *store.Job, t *store.Thread) error {
	if !t.Archived() {
		return Refuse("thread %q is not archived", t.Name)
	}
	if err := s.Store.UpdateThreadFields(t.ID, map[string]any{"archived_at": int64(0)}); err != nil {
		return err
	}
	s.arrive(j, t, BoardColumn(t))
	return nil
}

// DeleteThread removes an archived thread for good, its own dir included. A
// thread that lived in its project's own dir leaves that dir in place: the
// other threads' dirs sit under it.
func (s *Service) DeleteThread(j *store.Job, t *store.Thread) error {
	if !t.Archived() {
		return Refuse("thread %q is not archived", t.Name)
	}
	if s.liveSession(j, t) {
		return Refuse("thread %q still has a live tmux session", t.Name)
	}
	dir := s.Cfg.ThreadDir(j, t)
	if err := s.Store.DeleteThread(t.ID); err != nil {
		return err
	}
	if threadDirRe.MatchString(filepath.Base(dir)) && strings.HasPrefix(dir, s.Cfg.JobsDir()+string(filepath.Separator)) {
		_ = os.RemoveAll(dir)
	}
	return nil
}

const archiveAfter = 24 * 60 * 60

func (s *Service) ArchiveStale(now int64) ([]string, error) {
	projects, err := s.Store.ListJobs()
	if err != nil {
		return nil, err
	}
	var archived []string
	for _, j := range projects {
		if j.Closed() {
			continue
		}
		threads, err := s.Store.ListThreads(j.ID)
		if err != nil {
			return archived, err
		}
		for _, t := range threads {
			if t.State != "done" || t.Archived() || t.LaneID != 0 || now-t.UpdatedAt < archiveAfter {
				continue
			}
			if err := s.ArchiveThread(j, t); err != nil {
				if IsRefusal(err) {
					continue
				}
				return archived, fmt.Errorf("%s · %s: archive: %w", j.Slug, t.Name, err)
			}
			archived = append(archived, j.Slug+" · "+t.Name)
		}
	}
	return archived, nil
}

// RenameThread gives the thread a new name (its card's title).
func (s *Service) RenameThread(j *store.Job, t *store.Thread, name string) error {
	name, err := CleanThreadName(name)
	if err != nil {
		return err
	}
	return s.Store.UpdateThreadFields(t.ID, map[string]any{"name": name})
}

// MarkSeen takes the ring off the card the operator is looking at. A ring
// that is not there is left untouched.
func (s *Service) MarkSeen(j *store.Job, t *store.Thread) error {
	if t.AttentionAt == 0 {
		return nil
	}
	return s.Store.SetThreadAttention(t.ID, 0)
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
			return nil, Refuse("%s is not one of this thread's PRs", link)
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

// renameThreadSessions moves every live thread session to the project's new
// slug (Rename).
func (s *Service) renameThreadSessions(old, renamed *store.Job) error {
	threads, err := s.Store.ListThreads(renamed.ID)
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

// LookupThreadDir resolves a DRIVER_JOB_DIR to its project and thread.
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
