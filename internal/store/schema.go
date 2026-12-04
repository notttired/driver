package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"driver/internal/pi"
)

// migrations is the append-only list of schema steps; migrations[i] brings a
// database at user_version i to i+1. Never edit a shipped step — append.
var migrations = []migration{
	sqlStep(schemaV1), sqlStep(schemaV2), sqlStep(schemaV3), sqlStep(schemaV4), sqlStep(schemaV5), sqlStep(schemaV6), sqlStep(schemaV7),
	sqlStep(schemaV8), sqlStep(schemaV9), sqlStep(schemaV10), sqlStep(schemaV11), sqlStep(schemaV12), sqlStep(schemaV13), moveFirstPis, sqlStep(schemaV15),
	sqlStep(schemaV16), moveToProjects,
}

type migration func(*sql.Tx) error

func sqlStep(q string) migration {
	return func(tx *sql.Tx) error {
		_, err := tx.Exec(q)
		return err
	}
}

// schemaV1 creates the four tables the design calls for. Every column a Go
// scan reads into a plain string/int64 is NOT NULL with a same-typed default;
// only archived_at/archived_name are nullable, since NULL there is the
// meaningful "not archived". Timestamps are unix seconds.
const schemaV1 = `
CREATE TABLE jobs (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	slug          TEXT NOT NULL,
	dir           TEXT NOT NULL DEFAULT '',
	model         TEXT NOT NULL DEFAULT '',
	color         TEXT NOT NULL DEFAULT '',
	spec          TEXT NOT NULL DEFAULT '',
	notes         TEXT NOT NULL DEFAULT '',
	state         TEXT NOT NULL DEFAULT '' CHECK(state IN ('','working','blocked','done')),
	outcome       TEXT NOT NULL DEFAULT '',
	pi_session    TEXT NOT NULL DEFAULT '',
	tmux          TEXT NOT NULL DEFAULT '',
	started_at    INTEGER NOT NULL DEFAULT 0,
	finished_at   INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL DEFAULT 0,
	updated_at    INTEGER NOT NULL DEFAULT 0,
	archived_at   INTEGER NULL,
	archived_name TEXT NULL,
	rev           INTEGER NOT NULL DEFAULT 1
);
-- slug uniqueness only among active rows: archiving frees the slug
CREATE UNIQUE INDEX jobs_active_slug ON jobs(slug) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX jobs_archived_name ON jobs(archived_name) WHERE archived_at IS NOT NULL;

-- the board's manual order per column, keyed on the immutable job id; no FK
-- on purpose: a stale row is simply ignored by the render and pruned on the
-- next save of that column
CREATE TABLE board_order (
	"column"  TEXT NOT NULL,
	position  INTEGER NOT NULL,
	job_id    INTEGER NOT NULL,
	PRIMARY KEY ("column", position)
);

CREATE TABLE links (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	job_id     INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL DEFAULT 'url',
	url        TEXT NOT NULL,
	label      TEXT NOT NULL DEFAULT '',
	status     TEXT NOT NULL DEFAULT '',
	status_at  INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL DEFAULT 0,
	UNIQUE(job_id, url)
);

CREATE TABLE kv (
	key   TEXT PRIMARY KEY NOT NULL,
	value TEXT NOT NULL DEFAULT ''
);
`

// schemaV2 admits the stored state 'ready' (pi open at its prompt, nothing
// sent yet — docs/DESIGN.md "Lifecycle"). SQLite cannot alter a CHECK, so the
// jobs table is rebuilt: a copy with the new constraint, the rows moved, the
// indexes recreated. The links table keeps referencing jobs by id; see
// migrate for why foreign keys are off while this runs.
const schemaV2 = `
CREATE TABLE jobs_v2 (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	slug          TEXT NOT NULL,
	dir           TEXT NOT NULL DEFAULT '',
	model         TEXT NOT NULL DEFAULT '',
	color         TEXT NOT NULL DEFAULT '',
	spec          TEXT NOT NULL DEFAULT '',
	notes         TEXT NOT NULL DEFAULT '',
	state         TEXT NOT NULL DEFAULT '' CHECK(state IN ('','ready','working','blocked','done')),
	outcome       TEXT NOT NULL DEFAULT '',
	pi_session    TEXT NOT NULL DEFAULT '',
	tmux          TEXT NOT NULL DEFAULT '',
	started_at    INTEGER NOT NULL DEFAULT 0,
	finished_at   INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL DEFAULT 0,
	updated_at    INTEGER NOT NULL DEFAULT 0,
	archived_at   INTEGER NULL,
	archived_name TEXT NULL,
	rev           INTEGER NOT NULL DEFAULT 1
);
INSERT INTO jobs_v2 SELECT id, slug, dir, model, color, spec, notes, state, outcome, pi_session, tmux,
	started_at, finished_at, created_at, updated_at, archived_at, archived_name, rev FROM jobs;
DROP TABLE jobs;
ALTER TABLE jobs_v2 RENAME TO jobs;
CREATE UNIQUE INDEX jobs_active_slug ON jobs(slug) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX jobs_archived_name ON jobs(archived_name) WHERE archived_at IS NOT NULL;
`

// schemaV3 drops links.label: a link reads as its URL (the board shows a PR
// as #N, anything else as its host) and nothing writes a label any more. It
// also forgets the session scan offsets: from this version the scanner
// attaches the URLs in the operator's own messages too, so every existing
// session is read once more from its start (attaching is idempotent on
// (job_id, url); the pending PR calls are rebuilt by the same pass).
const schemaV3 = `
ALTER TABLE links DROP COLUMN label;
DELETE FROM kv WHERE key LIKE 'scan:%' OR key LIKE 'scan-pending:%';
`

// migrate applies every migration past the database's PRAGMA user_version,
// each step and its version bump in one transaction. Two things a table
// rebuild (v2) needs are handled around every step so no step has to know:
// foreign keys are off for the run (the pragma is a no-op inside a
// transaction, so it is set outside; with them on, DROP TABLE jobs would run
// an implicit DELETE first and cascade every link away), and the jobs
// AUTOINCREMENT counter is carried across (SQLite rebuilds it from the copied
// rows, which would hand a deleted job's id to the next job — board_order and
// the kv scan offsets are keyed on ids and must never see one reused).
func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	if version > len(migrations) {
		return fmt.Errorf("database is schema v%d but this binary only knows v%d — upgrade driver", version, len(migrations))
	}
	if version == len(migrations) {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("foreign_keys off: %w", err)
	}
	defer s.db.Exec(`PRAGMA foreign_keys = ON`)
	for v := version; v < len(migrations); v++ {
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", v+1, err)
		}
		seq, err := jobSeq(tx)
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: read job id counter: %w", v+1, err)
		}
		if err := migrations[v](tx); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", v+1, err)
		}
		if err := restoreJobSeq(tx, seq); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: restore job id counter: %w", v+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			tx.Rollback()
			return fmt.Errorf("set user_version %d: %w", v+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", v+1, err)
		}
	}
	return nil
}

// jobSeq reads the jobs table's AUTOINCREMENT counter: the highest id ever
// issued, 0 when no job was ever created (or before the table exists).
func jobSeq(tx *sql.Tx) (int64, error) {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'sqlite_sequence'`).Scan(&n); err != nil || n == 0 {
		return 0, err
	}
	var seq int64
	err := tx.QueryRow(`SELECT seq FROM sqlite_sequence WHERE name = 'jobs'`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

// restoreJobSeq raises the jobs counter back to seq when a step lowered it.
func restoreJobSeq(tx *sql.Tx, seq int64) error {
	if seq == 0 {
		return nil
	}
	if _, err := tx.Exec(`DELETE FROM sqlite_sequence WHERE name = 'jobs' AND seq < ?`, seq); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO sqlite_sequence(name, seq) SELECT 'jobs', ? WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'jobs')`, seq)
	return err
}

// schemaV4 adds jobs.name: the name the operator typed, shown on the card and
// in the overlay head. The slug derived from it stays the identifier (API,
// tmux session, job dir). Empty for jobs created before v4 — they show their
// slug.
const schemaV4 = `
ALTER TABLE jobs ADD COLUMN name TEXT NOT NULL DEFAULT '';
`

// schemaV5 adds jobs.attention_at: the moment the daemon moved the job into
// BLOCKED on its own (pi idle, asking, exited, silent — not an interrupt the
// operator sent) while the operator has not opened it since; 0 otherwise.
// The board draws such a card with a ring until it is opened.
const schemaV5 = `
ALTER TABLE jobs ADD COLUMN attention_at INTEGER NOT NULL DEFAULT 0;
`

const schemaV6 = `
ALTER TABLE links ADD COLUMN pinned_at INTEGER NOT NULL DEFAULT 0;
CREATE TABLE link_mentions (
	link_id  INTEGER NOT NULL REFERENCES links(id) ON DELETE CASCADE,
	entry_id TEXT NOT NULL,
	role     TEXT NOT NULL,
	PRIMARY KEY (link_id, entry_id)
);
INSERT INTO kv (key, value) SELECT 'scan-mentions:' || substr(key, 6), '0' FROM kv WHERE substr(key, 1, 5) = 'scan:';
`

const schemaV7 = `
INSERT OR REPLACE INTO kv (key, value) SELECT 'scan-mentions:' || substr(key, 6), '0' FROM kv WHERE substr(key, 1, 5) = 'scan:';
`

const schemaV8 = `
CREATE TABLE lanes (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	position   INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL DEFAULT 0
);
ALTER TABLE jobs ADD COLUMN lane_id INTEGER NOT NULL DEFAULT 0;
`

const schemaV9 = `
ALTER TABLE jobs ADD COLUMN watching_at INTEGER NOT NULL DEFAULT 0;
`

const schemaV10 = `
CREATE TABLE threads (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	job_id     INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	name       TEXT NOT NULL DEFAULT '',
	pi_session TEXT NOT NULL DEFAULT '',
	tmux       TEXT NOT NULL DEFAULT '',
	started_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL DEFAULT 0,
	closed_at  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX threads_job ON threads(job_id);
`

// schemaV11 adds jobs.thread_name: what the tab of the job's own pi is
// called when that pi was a thread before (closing the first tab promotes
// the next one); "" = the job's display name, as before.
const schemaV11 = `
ALTER TABLE jobs ADD COLUMN thread_name TEXT NOT NULL DEFAULT '';
`

const schemaV12 = `
ALTER TABLE jobs ADD COLUMN own_attention_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN attention_at INTEGER NOT NULL DEFAULT 0;
`

const schemaV15 = `
ALTER TABLE threads ADD COLUMN opened_from INTEGER NOT NULL DEFAULT 0;
`

const schemaV16 = `
ALTER TABLE threads ADD COLUMN issue_url TEXT NOT NULL DEFAULT '';
ALTER TABLE threads ADD COLUMN pr_urls TEXT NOT NULL DEFAULT '';
`

const schemaV13 = `
ALTER TABLE jobs DROP COLUMN watching_at;
DELETE FROM board_order WHERE "column" = 'watching';
`

func moveFirstPis(tx *sql.Tx) error {
	type first struct {
		id                                   int64
		slug, name, state, session, tmux, as string
		started, finished, attention         int64
		archived                             bool
	}
	rows, err := tx.Query(`SELECT id, slug, name, state, pi_session, tmux, thread_name, started_at, finished_at, own_attention_at, archived_at IS NOT NULL
		FROM jobs WHERE pi_session != '' AND state != ''`)
	if err != nil {
		return err
	}
	var firsts []first
	for rows.Next() {
		var f first
		if err := rows.Scan(&f.id, &f.slug, &f.name, &f.state, &f.session, &f.tmux, &f.as, &f.started, &f.finished, &f.attention, &f.archived); err != nil {
			rows.Close()
			return err
		}
		firsts = append(firsts, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, f := range firsts {
		open := !f.archived && (f.state == "ready" || f.state == "working" || f.state == "blocked")
		name := f.as
		if name == "" {
			name = f.name
		}
		if name == "" {
			name = f.slug
		}
		tmux, closedAt := f.tmux, int64(0)
		if !open {
			var last int64
			if err := tx.QueryRow(`SELECT COALESCE(MAX(closed_at), 0) FROM threads WHERE job_id = ?`, f.id).Scan(&last); err != nil {
				return err
			}
			tmux, closedAt = "", max(f.finished, last+1, 1)
		}
		res, err := tx.Exec(`INSERT INTO threads (job_id, name, pi_session, tmux, started_at, created_at, closed_at, attention_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			f.id, name, f.session, tmux, f.started, f.started, closedAt, f.attention)
		if err != nil {
			return err
		}
		tid, err := res.LastInsertId()
		if err != nil {
			return err
		}
		job := strconv.FormatInt(f.id, 10)
		for _, prefix := range []string{"scan:", "scan-pending:", "scan-mentions:"} {
			if _, err := tx.Exec(`UPDATE kv SET key = ? WHERE key = ?`, prefix+job+"/t"+strconv.FormatInt(tid, 10), prefix+job); err != nil {
				return err
			}
		}
		order, found, err := kvIDs(tx, "tab-order:"+job)
		if err != nil {
			return err
		}
		if found {
			order = swapID(order, 0, tid)
		} else {
			order = []int64{tid}
			others, err := tx.Query(`SELECT id FROM threads WHERE job_id = ? AND id != ? ORDER BY id`, f.id, tid)
			if err != nil {
				return err
			}
			for others.Next() {
				var id int64
				if err := others.Scan(&id); err != nil {
					others.Close()
					return err
				}
				order = append(order, id)
			}
			others.Close()
		}
		if err := setKVIDs(tx, "tab-order:"+job, order); err != nil {
			return err
		}
		if !open {
			done, _, err := kvIDs(tx, "done-tabs:"+job)
			if err != nil {
				return err
			}
			if err := setKVIDs(tx, "done-tabs:"+job, append([]int64{tid}, done...)); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(`UPDATE jobs SET pi_session = '', tmux = '', thread_name = '', own_attention_at = 0`)
	return err
}

func kvIDs(tx *sql.Tx, key string) ([]int64, bool, error) {
	var raw string
	err := tx.QueryRow(`SELECT value FROM kv WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var ids []int64
	_ = json.Unmarshal([]byte(raw), &ids)
	return ids, true, nil
}

func setKVIDs(tx *sql.Tx, key string, ids []int64) error {
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, string(raw))
	return err
}

func swapID(ids []int64, from, to int64) []int64 {
	out := make([]int64, 0, len(ids)+1)
	swapped := false
	for _, id := range ids {
		if id == from {
			id, swapped = to, true
		}
		out = append(out, id)
	}
	if !swapped {
		out = append([]int64{to}, out...)
	}
	return out
}

const schemaV17 = `
ALTER TABLE threads ADD COLUMN state TEXT NOT NULL DEFAULT '';
ALTER TABLE threads ADD COLUMN outcome TEXT NOT NULL DEFAULT '';
ALTER TABLE threads ADD COLUMN finished_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN archived_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN lane_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE threads ADD COLUMN color TEXT NOT NULL DEFAULT '';
ALTER TABLE threads ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN label TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN closed_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE lanes ADD COLUMN job_id INTEGER NOT NULL DEFAULT 0;
CREATE TABLE card_order (
	job_id    INTEGER NOT NULL,
	"column"  TEXT NOT NULL,
	position  INTEGER NOT NULL,
	thread_id INTEGER NOT NULL,
	PRIMARY KEY (job_id, "column", position)
);
CREATE INDEX card_order_thread ON card_order(thread_id);
`

type oldJob struct {
	id, lane, finished, updated int64
	slug, state                 string
}

func (j oldJob) column() string {
	switch {
	case j.lane != 0:
		return LaneColumn(j.lane)
	case j.state == "working", j.state == "blocked", j.state == "done":
		return j.state
	}
	return "draft"
}

func moveToProjects(tx *sql.Tx) error {
	if _, err := tx.Exec(schemaV17); err != nil {
		return err
	}
	lanes, err := oldLanes(tx)
	if err != nil {
		return err
	}
	columns, hasColumns, err := kvStrings(tx, "board-columns")
	if err != nil {
		return err
	}
	jobs, err := oldJobs(tx, columns, lanes)
	if err != nil {
		return err
	}
	at := now()
	for position, j := range jobs {
		label := ""
		clones := map[string]string{}
		for _, l := range lanes {
			if l.ID == j.lane {
				label = l.Name
			}
			res, err := tx.Exec(`INSERT INTO lanes (name, position, created_at, job_id) VALUES (?, ?, ?, ?)`, l.Name, l.Position, at, j.id)
			if err != nil {
				return err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			clones[LaneColumn(l.ID)] = LaneColumn(id)
		}
		closed := int64(0)
		if j.state == "done" {
			closed = max(j.finished, 1)
		}
		if _, err := tx.Exec(`UPDATE jobs SET label = ?, position = ?, closed_at = ? WHERE id = ?`, label, position, closed, j.id); err != nil {
			return err
		}
		if hasColumns {
			own := make([]string, 0, len(columns))
			for _, c := range columns {
				if clone, ok := clones[c]; ok {
					c = clone
				}
				own = append(own, c)
			}
			raw, err := json.Marshal(own)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO kv (key, value) VALUES (?, ?)`, "board-columns:"+strconv.FormatInt(j.id, 10), string(raw)); err != nil {
				return err
			}
		}
		if err := moveTabs(tx, j); err != nil {
			return err
		}
	}
	return nil
}

func moveTabs(tx *sql.Tx, j oldJob) error {
	type tab struct {
		id, closed int64
		session    string
	}
	rows, err := tx.Query(`SELECT id, closed_at, pi_session FROM threads WHERE job_id = ? ORDER BY id`, j.id)
	if err != nil {
		return err
	}
	var tabs []tab
	byID := map[int64]tab{}
	for rows.Next() {
		var t tab
		if err := rows.Scan(&t.id, &t.closed, &t.session); err != nil {
			rows.Close()
			return err
		}
		tabs = append(tabs, t)
		byID[t.id] = t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	job := strconv.FormatInt(j.id, 10)
	kept := map[int64]bool{}
	switch j.state {
	case "ready", "working", "blocked", "":
		for _, t := range tabs {
			kept[t.id] = t.closed == 0
		}
	case "done":
		reopen, _, err := kvIDs(tx, "done-tabs:"+job)
		if err != nil {
			return err
		}
		if len(reopen) == 0 {
			var last tab
			for _, t := range tabs {
				if t.closed >= last.closed {
					last = t
				}
			}
			reopen = []int64{last.id}
		}
		for _, id := range reopen {
			kept[id] = true
		}
	}
	saved, _, err := kvIDs(tx, "tab-order:"+job)
	if err != nil {
		return err
	}
	order := make([]int64, 0, len(tabs))
	placed := map[int64]bool{}
	for _, id := range saved {
		if _, ok := byID[id]; ok && !placed[id] {
			placed[id] = true
			order = append(order, id)
		}
	}
	for _, t := range tabs {
		if !placed[t.id] {
			order = append(order, t.id)
		}
	}
	position := map[string]int{}
	for _, id := range order {
		if !kept[id] {
			continue
		}
		state, at := j.state, j.updated
		if j.state == "done" {
			state = "blocked"
		} else if said, when := tabStatus(byID[id].session); said != "" {
			state = said
			if when != 0 {
				at = when
			}
		}
		column := oldJob{state: state}.column()
		if _, err := tx.Exec(`UPDATE threads SET state = ?, updated_at = ? WHERE id = ?`, state, at, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO card_order (job_id, "column", position, thread_id) VALUES (?, ?, ?, ?)`, j.id, column, position[column], id); err != nil {
			return err
		}
		position[column]++
	}
	for _, t := range tabs {
		if kept[t.id] {
			continue
		}
		if _, err := tx.Exec(`UPDATE threads SET state = 'done', finished_at = ?, archived_at = ?, updated_at = ? WHERE id = ?`, t.closed, max(t.closed, 1), t.closed, t.id); err != nil {
			return err
		}
	}
	return nil
}

func tabStatus(session string) (string, int64) {
	if session == "" {
		return "", 0
	}
	st, found, err := pi.ReadStatus(filepath.Join(filepath.Dir(session), "status.json"))
	if err != nil || !found {
		return "", 0
	}
	switch st.State {
	case "":
		return "", 0
	case "ready", "working":
		return st.State, st.TS
	}
	return "blocked", st.TS
}

func oldLanes(tx *sql.Tx) ([]Lane, error) {
	rows, err := tx.Query(`SELECT id, name, position FROM lanes ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Lane
	for rows.Next() {
		var l Lane
		if err := rows.Scan(&l.ID, &l.Name, &l.Position); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func oldJobs(tx *sql.Tx, columns []string, lanes []Lane) ([]oldJob, error) {
	rows, err := tx.Query(`SELECT id, slug, state, lane_id, finished_at, updated_at FROM jobs WHERE archived_at IS NULL ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	byID := map[int64]oldJob{}
	members := map[string][]int64{}
	for rows.Next() {
		var j oldJob
		if err := rows.Scan(&j.id, &j.slug, &j.state, &j.lane, &j.finished, &j.updated); err != nil {
			rows.Close()
			return nil, err
		}
		byID[j.id] = j
		members[j.column()] = append(members[j.column()], j.id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	order := map[string][]int64{}
	rows, err = tx.Query(`SELECT "column", job_id FROM board_order ORDER BY "column", position`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var col string
		var id int64
		if err := rows.Scan(&col, &id); err != nil {
			rows.Close()
			return nil, err
		}
		order[col] = append(order[col], id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	all := append([]string{}, columns...)
	for _, c := range []string{"draft", "working", "blocked", "done"} {
		all = append(all, c)
	}
	for _, l := range lanes {
		all = append(all, LaneColumn(l.ID))
	}
	var out []oldJob
	seen := map[string]bool{}
	for _, c := range all {
		if seen[c] {
			continue
		}
		seen[c] = true
		for _, id := range ApplyColumnOrder(members[c], order[c]) {
			out = append(out, byID[id])
		}
	}
	return out, nil
}

func kvStrings(tx *sql.Tx, key string) ([]string, bool, error) {
	var raw string
	err := tx.QueryRow(`SELECT value FROM kv WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	return out, true, nil
}
