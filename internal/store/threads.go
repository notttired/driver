package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Thread is one pi on a job: a tab. Each has its own session file, tmux
// session and status, in a dir of its own under the job dir. ClosedAt set =
// its pi was closed; the row and its session file stay, so what it said
// remains part of the job.
type Thread struct {
	ID          int64
	JobID       int64
	Name        string
	PiSession   string
	Tmux        string
	StartedAt   int64
	CreatedAt   int64
	ClosedAt    int64
	AttentionAt int64
	OpenedFrom  int64
	IssueURL    string
	PRURLs      []string
	State       string
	Outcome     string
	FinishedAt  int64
	ArchivedAt  int64
	LaneID      int64
	Model       string
	Color       string
	UpdatedAt   int64
}

// Closed reports whether the thread's pi was closed.
func (t *Thread) Closed() bool { return t.ClosedAt != 0 }

func (t *Thread) Archived() bool { return t.ArchivedAt != 0 }

const threadColumns = `id, job_id, name, pi_session, tmux, started_at, created_at, closed_at, attention_at, opened_from, issue_url, pr_urls,
	state, outcome, finished_at, archived_at, lane_id, model, color, updated_at`

func scanThread(row interface{ Scan(...any) error }) (*Thread, error) {
	var t Thread
	var prs string
	if err := row.Scan(&t.ID, &t.JobID, &t.Name, &t.PiSession, &t.Tmux, &t.StartedAt, &t.CreatedAt, &t.ClosedAt, &t.AttentionAt, &t.OpenedFrom, &t.IssueURL, &prs,
		&t.State, &t.Outcome, &t.FinishedAt, &t.ArchivedAt, &t.LaneID, &t.Model, &t.Color, &t.UpdatedAt); err != nil {
		return nil, err
	}
	if prs != "" {
		_ = json.Unmarshal([]byte(prs), &t.PRURLs)
	}
	return &t, nil
}

// CreateThread inserts t and fills in its ID and CreatedAt.
func (s *Store) CreateThread(t *Thread) (int64, error) {
	if t.CreatedAt == 0 {
		t.CreatedAt = now()
	}
	if t.UpdatedAt == 0 {
		t.UpdatedAt = t.CreatedAt
	}
	res, err := s.db.Exec(`INSERT INTO threads (job_id, name, pi_session, tmux, started_at, created_at, closed_at, attention_at, opened_from,
		state, outcome, finished_at, archived_at, lane_id, model, color, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.JobID, t.Name, t.PiSession, t.Tmux, t.StartedAt, t.CreatedAt, t.ClosedAt, t.AttentionAt, t.OpenedFrom,
		t.State, t.Outcome, t.FinishedAt, t.ArchivedAt, t.LaneID, t.Model, t.Color, t.UpdatedAt)
	if err != nil {
		return 0, fmt.Errorf("create thread on job %d: %w", t.JobID, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("create thread on job %d: %w", t.JobID, err)
	}
	t.ID = id
	return id, nil
}

// GetThread returns the thread with id, or ErrNotFound.
func (s *Store) GetThread(id int64) (*Thread, error) {
	t, err := scanThread(s.db.QueryRow(`SELECT `+threadColumns+` FROM threads WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get thread %d: %w", id, err)
	}
	return t, nil
}

// ListThreads returns a job's threads, open and closed, oldest first.
func (s *Store) ListThreads(jobID int64) ([]*Thread, error) {
	rows, err := s.db.Query(`SELECT `+threadColumns+` FROM threads WHERE job_id = ? ORDER BY id`, jobID)
	if err != nil {
		return nil, fmt.Errorf("list threads of job %d: %w", jobID, err)
	}
	defer rows.Close()
	out := []*Thread{}
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, fmt.Errorf("list threads of job %d: %w", jobID, err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

var threadFieldColumns = map[string]bool{"name": true, "pi_session": true, "tmux": true, "started_at": true, "closed_at": true, "attention_at": true, "issue_url": true, "pr_urls": true,
	"state": true, "outcome": true, "finished_at": true, "archived_at": true, "lane_id": true, "model": true, "color": true, "updated_at": true, "opened_from": true}

// UpdateThreadFields applies a partial update to thread id.
func (s *Store) UpdateThreadFields(id int64, fields map[string]any) error {
	if len(fields) == 0 {
		return fmt.Errorf("update thread %d: no fields", id)
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		if !threadFieldColumns[k] {
			return fmt.Errorf("update thread %d: field %q is not updatable", id, k)
		}
		keys = append(keys, k)
	}
	set, args := threadSet(keys, fields)
	res, err := s.db.Exec(`UPDATE threads SET `+set+` WHERE id = ?`, append(args, id)...)
	if err != nil {
		return fmt.Errorf("update thread %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("update thread %d: %w", id, ErrNotFound)
	}
	return nil
}

func threadSet(keys []string, fields map[string]any) (string, []any) {
	sort.Strings(keys)
	set := ""
	args := make([]any, 0, len(keys)+3)
	for _, k := range keys {
		set += k + " = ?, "
		args = append(args, fields[k])
	}
	if _, stamped := fields["updated_at"]; stamped {
		return strings.TrimSuffix(set, ", "), args
	}
	return set + "updated_at = ?", append(args, now())
}

func (s *Store) MoveThreadState(id int64, from, to string, fields map[string]any) (bool, error) {
	all := map[string]any{"state": to}
	for k, v := range fields {
		if !threadFieldColumns[k] {
			return false, fmt.Errorf("move thread %d: field %q is not updatable", id, k)
		}
		all[k] = v
	}
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	set, args := threadSet(keys, all)
	res, err := s.db.Exec(`UPDATE threads SET `+set+` WHERE id = ? AND state = ?`, append(args, id, from)...)
	if err != nil {
		return false, fmt.Errorf("move thread %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) SetThreadAttention(id, at int64) error {
	if _, err := s.db.Exec(`UPDATE threads SET attention_at = ? WHERE id = ?`, at, id); err != nil {
		return fmt.Errorf("set thread attention %d: %w", id, err)
	}
	return nil
}

func (s *Store) SetThreadWork(id int64, issue string, prs []string) error {
	raw := ""
	if len(prs) > 0 {
		b, err := json.Marshal(prs)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	return s.UpdateThreadFields(id, map[string]any{"issue_url": issue, "pr_urls": raw})
}

// DeleteThread removes one thread.
func (s *Store) DeleteThread(id int64) error {
	if _, err := s.db.Exec(`DELETE FROM threads WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete thread %d: %w", id, err)
	}
	return nil
}

// DeleteThreads removes every thread of a job.
func (s *Store) DeleteThreads(jobID int64) error {
	if _, err := s.db.Exec(`DELETE FROM threads WHERE job_id = ?`, jobID); err != nil {
		return fmt.Errorf("delete threads of job %d: %w", jobID, err)
	}
	return nil
}
