package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "driver.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestJobsLifecycle(t *testing.T) {
	s := open(t)
	j := &Job{Slug: "alpha", Name: "Alpha job", Dir: "/tmp", Spec: "do it"}
	id, err := s.CreateJob(j)
	if err != nil || id == 0 || j.Rev != 1 {
		t.Fatalf("create: %v id=%d rev=%d", err, id, j.Rev)
	}
	if _, err := s.CreateJob(&Job{Slug: "alpha"}); !errors.Is(err, ErrSlugTaken) {
		t.Fatalf("duplicate slug: %v", err)
	}
	got, err := s.GetJobBySlug("alpha")
	if err != nil || got.Spec != "do it" || got.Name != "Alpha job" || got.DisplayName() != "Alpha job" || got.CreatedAt == 0 {
		t.Fatalf("get: %v %+v", err, got)
	}
	rev, err := s.UpdateJobFields(id, got.Rev, map[string]any{"state": "working", "started_at": int64(5)})
	if err != nil || rev != 2 {
		t.Fatalf("update: %v rev=%d", err, rev)
	}
	if _, err := s.UpdateJobFields(id, 1, map[string]any{"state": "blocked"}); !errors.Is(err, ErrStaleRev) {
		t.Fatalf("stale rev: %v", err)
	}
	if _, err := s.UpdateJobFields(id, 2, map[string]any{"bogus": 1}); err == nil {
		t.Fatal("bogus field accepted")
	}
	if _, err := s.UpdateJobFields(999, 1, map[string]any{"state": "done"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestReopenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "driver.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateJob(&Job{Slug: "keep"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()
	if _, err := s.GetJobBySlug("keep"); err != nil {
		t.Fatalf("row lost across reopen: %v", err)
	}
}

func TestArchiveUnarchiveDelete(t *testing.T) {
	s := open(t)
	j := &Job{Slug: "foo", State: "done"}
	id, _ := s.CreateJob(j)
	name, err := s.ArchiveJob(id)
	if err != nil || name != "foo-1" {
		t.Fatalf("archive: %v %q", err, name)
	}
	if _, err := s.GetJobBySlug("foo"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived job still active: %v", err)
	}
	a, err := s.GetArchivedJobByName("foo-1")
	if err != nil || !a.Archived() || a.Slug != "foo" {
		t.Fatalf("archived lookup: %v %+v", err, a)
	}
	if _, err := s.UpdateJobFields(id, a.Rev, map[string]any{"notes": "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived must be immutable: %v", err)
	}
	// slug is free again
	id2, err := s.CreateJob(&Job{Slug: "foo"})
	if err != nil {
		t.Fatalf("reuse freed slug: %v", err)
	}
	if err := s.UnarchiveJob(id); !errors.Is(err, ErrSlugTaken) {
		t.Fatalf("unarchive onto taken slug: %v", err)
	}
	if err := s.DeleteJob(id2); err != nil {
		t.Fatal(err)
	}
	if err := s.UnarchiveJob(id); err != nil {
		t.Fatalf("unarchive: %v", err)
	}
	if got, err := s.GetJobBySlug("foo"); err != nil || got.ID != id || got.Archived() {
		t.Fatalf("restored: %v %+v", err, got)
	}
	if err := s.DeleteJob(42); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	list, _ := s.ListArchivedJobs()
	if len(list) != 0 {
		t.Fatalf("archived list: %d", len(list))
	}
}

func TestBoardOrder(t *testing.T) {
	s := open(t)
	if err := s.SetBoardColumn("draft", []int64{3, 1, 3, 0, 2}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBoardColumn("working", []int64{2}); err != nil {
		t.Fatal(err)
	}
	o, err := s.GetBoardOrder()
	if err != nil {
		t.Fatal(err)
	}
	if got := o["draft"]; len(got) != 2 || got[0] != 3 || got[1] != 1 {
		t.Fatalf("draft order = %v (2 must have moved to working)", got)
	}
	if got := o["working"]; len(got) != 1 || got[0] != 2 {
		t.Fatalf("working order = %v", got)
	}
	// unlisted first (in given order), listed after in stored order, stale ignored
	got := ApplyColumnOrder([]int64{1, 5, 3, 9}, []int64{3, 7, 1})
	want := []int64{5, 9, 3, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ApplyColumnOrder = %v, want %v", got, want)
		}
	}
}

func TestMigrateV3(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{schemaV1, schemaV2, `PRAGMA user_version = 2`,
		`INSERT INTO jobs (id, slug) VALUES (4, 'a')`,
		`INSERT INTO links (job_id, kind, url, label) VALUES (4, 'url', 'https://e.com/x', 'old label')`,
		`INSERT INTO kv VALUES ('scan:4', '120'), ('scan-pending:4', '["c1"]'), ('models', 'keep')`} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	s.db.QueryRow(`PRAGMA user_version`).Scan(&version)
	if version != len(migrations) {
		t.Fatalf("user_version %d", version)
	}
	var hasLabel int
	s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('links') WHERE name = 'label'`).Scan(&hasLabel)
	if hasLabel != 0 {
		t.Fatal("label column survived")
	}
	var n int
	var url, kind string
	s.db.QueryRow(`SELECT COUNT(*), MAX(url), MAX(kind) FROM links WHERE job_id = 4`).Scan(&n, &url, &kind)
	if n != 1 || url != "https://e.com/x" || kind != "url" {
		t.Fatalf("links after migration: %d %s %s", n, url, kind)
	}
	for _, k := range []string{"scan:4", "scan-pending:4"} {
		if _, err := s.GetKV(k); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s must be forgotten: %v", k, err)
		}
	}
	if v, _ := s.GetKV("models"); v != "keep" {
		t.Fatalf("models kv = %q", v)
	}
	// the next job id is still past the one that exists
	id, _ := s.CreateJob(&Job{Slug: "b"})
	if id != 5 {
		t.Fatalf("next id %d", id)
	}
}

func TestKV(t *testing.T) {
	s := open(t)
	if _, err := s.GetKV("x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_ = s.SetKV("x", "1")
	_ = s.SetKV("x", "2")
	if v, _ := s.GetKV("x"); v != "2" {
		t.Fatalf("v = %q", v)
	}
	_ = s.DeleteKV("x")
	if _, err := s.GetKV("x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestDeleteKVPrefix(t *testing.T) {
	s := open(t)
	for k, v := range map[string]string{"scan:1": "a", "scan:2": "b", "scan-pending:1": "x", "scanner-generation": "2"} {
		s.SetKV(k, v)
	}
	if err := s.DeleteKVPrefix("scan:"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"scan:1", "scan:2"} {
		if _, err := s.GetKV(k); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s survived: %v", k, err)
		}
	}
	if v, _ := s.GetKV("scan-pending:1"); v != "x" {
		t.Fatalf("scan-pending:1 = %q", v)
	}
	if v, _ := s.GetKV("scanner-generation"); v != "2" {
		t.Fatalf("scanner-generation = %q (the prefix must not reach it)", v)
	}
}

func TestMigrateV5(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v4.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{schemaV1, schemaV2, schemaV3, schemaV4, `PRAGMA user_version = 4`,
		`INSERT INTO jobs (id, slug, state) VALUES (7, 'quiet', 'blocked')`} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	s.db.QueryRow(`PRAGMA user_version`).Scan(&version)
	if version != len(migrations) {
		t.Fatalf("user_version %d", version)
	}
	// a blocked job from before v5 wears no ring
	old, err := s.GetJobByID(7)
	if err != nil || old.AttentionAt != 0 {
		t.Fatalf("old job after migration: %v %+v", err, old)
	}
	// the tick sets it with the state (rev-gated); opening clears it without
	// touching rev or updated_at
	rev, err := s.UpdateJobFields(7, old.Rev, map[string]any{"attention_at": int64(1234)})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetJobByID(7)
	if got.AttentionAt != 1234 || got.Rev != rev {
		t.Fatalf("set: %+v", got)
	}
	if err := s.SetAttention(7, 0); err != nil {
		t.Fatal(err)
	}
	after, _ := s.GetJobByID(7)
	if after.AttentionAt != 0 || after.Rev != rev || after.UpdatedAt != got.UpdatedAt {
		t.Fatalf("clear: %+v", after)
	}
	if err := s.SetAttention(99, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("clear on nothing: %v", err)
	}
}

func TestAppendToColumn(t *testing.T) {
	s := open(t)
	a, _ := s.CreateJob(&Job{Slug: "a"})
	b, _ := s.CreateJob(&Job{Slug: "b"})
	c, _ := s.CreateJob(&Job{Slug: "c"})
	// a column's arrivals line up in order
	for i, id := range []int64{b, a} {
		if ok, err := s.AppendToColumn("blocked", id); err != nil || !ok {
			t.Fatalf("append %d: %v %v", i, ok, err)
		}
	}
	order, _ := s.GetBoardOrder()
	if got := order["blocked"]; len(got) != 2 || got[0] != b || got[1] != a {
		t.Fatalf("blocked order %v", got)
	}
	// already listed: left where it is
	if ok, err := s.AppendToColumn("blocked", b); err != nil || ok {
		t.Fatalf("append listed: %v %v", ok, err)
	}
	order, _ = s.GetBoardOrder()
	if got := order["blocked"]; got[0] != b || got[1] != a {
		t.Fatalf("blocked order after no-op %v", got)
	}
	// moving on: the job leaves the old column's order and joins the end of the new one
	if err := s.SetBoardColumn("working", []int64{c}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.AppendToColumn("working", a); err != nil || !ok {
		t.Fatalf("move: %v %v", ok, err)
	}
	order, _ = s.GetBoardOrder()
	if got := order["working"]; len(got) != 2 || got[0] != c || got[1] != a {
		t.Fatalf("working order %v", got)
	}
	if got := order["blocked"]; len(got) != 1 || got[0] != b {
		t.Fatalf("blocked order after move %v", got)
	}
	// positions stay dense enough to keep appending after a reorder left gaps
	if err := s.SetBoardColumn("working", []int64{a}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.AppendToColumn("working", c); err != nil || !ok {
		t.Fatalf("re-append: %v %v", ok, err)
	}
	order, _ = s.GetBoardOrder()
	if got := order["working"]; len(got) != 2 || got[0] != a || got[1] != c {
		t.Fatalf("working order after re-append %v", got)
	}
}

func TestMigrateV6(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v5.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, `PRAGMA user_version = 5`,
		`INSERT INTO jobs (id, slug) VALUES (3, 'scanned'), (4, 'never-scanned')`,
		`INSERT INTO links (job_id, kind, url, created_at) VALUES (3, 'url', 'https://e.com/kept', 10)`,
		`INSERT INTO kv VALUES ('scan:3', '4096'), ('scan-pending:3', '["c1"]'), ('scanner-generation', '2')`} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	s.db.QueryRow(`PRAGMA user_version`).Scan(&version)
	if version != len(migrations) {
		t.Fatalf("user_version %d", version)
	}
	var n int
	var url string
	s.db.QueryRow(`SELECT COUNT(*), MAX(url) FROM links WHERE job_id = 3`).Scan(&n, &url)
	if n != 1 || url != "https://e.com/kept" {
		t.Fatalf("links after migration: %d %s", n, url)
	}
	for k, want := range map[string]string{"scan:3": "4096", "scan-pending:3": `["c1"]`, "scanner-generation": "2", "scan-mentions:3": "0"} {
		if v, err := s.GetKV(k); err != nil || v != want {
			t.Errorf("%s = %q %v, want %q", k, v, err, want)
		}
	}
	if _, err := s.GetKV("scan-mentions:4"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a job never scanned has nothing to count again: %v", err)
	}
}

func TestMigrateV7(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v6.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, `PRAGMA user_version = 6`,
		`INSERT INTO jobs (id, slug) VALUES (3, 'scanned'), (4, 'counting'), (5, 'never-scanned')`,
		`INSERT INTO kv VALUES ('scan:3', '4096'), ('scan:4', '100'), ('scan-mentions:4', '40'), ('scanner-generation', '2')`} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	s.db.QueryRow(`PRAGMA user_version`).Scan(&version)
	if version != len(migrations) {
		t.Fatalf("user_version %d", version)
	}
	for k, want := range map[string]string{"scan:3": "4096", "scan:4": "100", "scan-mentions:3": "0", "scan-mentions:4": "0", "scanner-generation": "2"} {
		if v, err := s.GetKV(k); err != nil || v != want {
			t.Errorf("%s = %q %v, want %q", k, v, err, want)
		}
	}
	if _, err := s.GetKV("scan-mentions:5"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a job never scanned has nothing to read again: %v", err)
	}
}

func TestMigrateV4(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{schemaV1, schemaV2, schemaV3, `PRAGMA user_version = 3`,
		`INSERT INTO jobs (id, slug) VALUES (4, 'old-job')`} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	s.db.QueryRow(`PRAGMA user_version`).Scan(&version)
	if version != len(migrations) {
		t.Fatalf("user_version %d", version)
	}
	// a job from before v4 has no name and goes by its slug
	old, err := s.GetJobByID(4)
	if err != nil || old.Name != "" || old.DisplayName() != "old-job" {
		t.Fatalf("old job after migration: %v %+v", err, old)
	}
	// names round-trip and can be cleared
	j := &Job{Slug: "named", Name: "Named Job"}
	if _, err := s.CreateJob(j); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetJobBySlug("named")
	if got.Name != "Named Job" || got.DisplayName() != "Named Job" {
		t.Fatalf("name: %+v", got)
	}
	if _, err := s.UpdateJobFields(got.ID, got.Rev, map[string]any{"name": ""}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetJobBySlug("named")
	if got.Name != "" || got.DisplayName() != "named" {
		t.Fatalf("cleared name: %+v", got)
	}
}

func TestLanes(t *testing.T) {
	s := open(t)
	later, err := s.AddLane("later")
	if err != nil || later.ID == 0 || later.Name != "later" {
		t.Fatalf("add: %+v %v", later, err)
	}
	review, _ := s.AddLane("review")
	lanes, err := s.ListLanes()
	if err != nil || len(lanes) != 2 || lanes[0].ID != later.ID || lanes[1].ID != review.ID {
		t.Fatalf("list: %v %v", lanes, err)
	}
	if err := s.RenameLane(review.ID, "in review"); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameLane(99, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename missing: %v", err)
	}
	lanes, _ = s.ListLanes()
	if lanes[1].Name != "in review" {
		t.Fatalf("renamed: %+v", lanes[1])
	}

	a, _ := s.CreateJob(&Job{Slug: "a", State: "working"})
	b, _ := s.CreateJob(&Job{Slug: "b", State: "working", LaneID: later.ID})
	ja, _ := s.GetJobByID(a)
	if _, err := s.UpdateJobFields(a, ja.Rev, map[string]any{"lane_id": later.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetJobByID(a); got.LaneID != later.ID {
		t.Fatalf("lane_id: %+v", got)
	}
	for _, id := range []int64{b, a} {
		if ok, err := s.AppendToColumn(LaneColumn(later.ID), id); err != nil || !ok {
			t.Fatalf("append to lane: %v %v", ok, err)
		}
	}
	// a state change does not pull a parked job into a state column
	if ok, err := s.AppendToColumn("blocked", a); err != nil || ok {
		t.Fatalf("append parked job to a state column: %v %v", ok, err)
	}
	order, _ := s.GetBoardOrder()
	if got := order[LaneColumn(later.ID)]; len(got) != 2 || got[0] != b || got[1] != a {
		t.Fatalf("lane order %v", got)
	}
	if len(order["blocked"]) != 0 {
		t.Fatalf("blocked order %v", order["blocked"])
	}

	if _, err := s.DeleteLane(later.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.DeleteLane(later.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	lanes, _ = s.ListLanes()
	if len(lanes) != 1 || lanes[0].ID != review.ID {
		t.Fatalf("lanes after delete: %v", lanes)
	}
	if id, ok := ParseLaneColumn(LaneColumn(7)); !ok || id != 7 {
		t.Fatalf("ParseLaneColumn: %d %v", id, ok)
	}
	for _, c := range []string{"draft", "lane:", "lane:x", "lane:0", "lane:-1"} {
		if _, ok := ParseLaneColumn(c); ok {
			t.Fatalf("ParseLaneColumn(%q) parsed", c)
		}
	}
}

func TestMigrateV8(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v7.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, `PRAGMA user_version = 7`,
		`INSERT INTO jobs (id, slug) VALUES (4, 'old-job')`} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	s.db.QueryRow(`PRAGMA user_version`).Scan(&version)
	if version != len(migrations) {
		t.Fatalf("user_version %d", version)
	}
	old, err := s.GetJobByID(4)
	if err != nil || old.LaneID != 0 {
		t.Fatalf("old job after migration: %v %+v", err, old)
	}
	lanes, err := s.ListLanes()
	if err != nil || len(lanes) != 0 {
		t.Fatalf("lanes: %v %v", lanes, err)
	}
}

func TestThreads(t *testing.T) {
	s := open(t)
	j := &Job{Slug: "multi", Dir: "/tmp"}
	if _, err := s.CreateJob(j); err != nil {
		t.Fatal(err)
	}
	other := &Job{Slug: "other", Dir: "/tmp"}
	if _, err := s.CreateJob(other); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ListThreads(j.ID); err != nil || len(got) != 0 {
		t.Fatalf("no threads yet: %v %v", got, err)
	}
	a := &Thread{JobID: j.ID, Name: "CI", PiSession: "/x/t1/session.jsonl", Tmux: "drv-multi-1-t1", StartedAt: 5}
	if _, err := s.CreateThread(a); err != nil || a.ID == 0 || a.CreatedAt == 0 {
		t.Fatalf("create: %v %+v", err, a)
	}
	b := &Thread{JobID: j.ID, Name: "Docs"}
	if _, err := s.CreateThread(b); err != nil || b.ID <= a.ID {
		t.Fatalf("second thread: %v %+v", err, b)
	}
	if _, err := s.CreateThread(&Thread{JobID: other.ID, Name: "elsewhere"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListThreads(j.ID)
	if err != nil || len(got) != 2 || got[0].ID != a.ID || got[1].ID != b.ID || got[0].Name != "CI" || got[0].Tmux != "drv-multi-1-t1" {
		t.Fatalf("list in creation order, this job's only: %v %+v", err, got)
	}
	if one, err := s.GetThread(a.ID); err != nil || one.JobID != j.ID || one.PiSession != a.PiSession {
		t.Fatalf("get: %v %+v", err, one)
	}
	if _, err := s.GetThread(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown thread: %v", err)
	}
	if err := s.UpdateThreadFields(a.ID, map[string]any{"closed_at": int64(9), "name": "CI (old)"}); err != nil {
		t.Fatal(err)
	}
	if one, _ := s.GetThread(a.ID); one.ClosedAt != 9 || one.Name != "CI (old)" || !one.Closed() {
		t.Fatalf("after update: %+v", one)
	}
	if err := s.UpdateThreadFields(a.ID, map[string]any{"job_id": int64(2)}); err == nil {
		t.Fatal("job_id is not updatable")
	}
	if err := s.UpdateThreadFields(999, map[string]any{"name": "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update unknown: %v", err)
	}
	if err := s.DeleteThreads(j.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListThreads(j.ID); len(got) != 0 {
		t.Fatalf("after delete: %+v", got)
	}
	if got, _ := s.ListThreads(other.ID); len(got) != 1 {
		t.Fatalf("the other job's thread stays: %+v", got)
	}
	// a deleted job takes its threads along
	if err := s.DeleteJob(other.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListThreads(other.ID); len(got) != 0 {
		t.Fatalf("cascade: %+v", got)
	}
}

func TestMigrateV14(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v13.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, schemaV8, schemaV9, schemaV10, schemaV11, schemaV12, schemaV13, `PRAGMA user_version = 13`,
		`INSERT INTO jobs (id, slug, name, state, pi_session, tmux, started_at, thread_name, own_attention_at) VALUES
			(1, 'open', 'Open', 'working', '/j/open-1/session.jsonl', 'drv-open-1', 100, 'Topic I', 9),
			(2, 'plain', '', 'blocked', '/j/plain-2/session.jsonl', 'drv-plain-2', 200, '', 0),
			(3, 'shut', 'Shut', 'done', '/j/shut-3/session.jsonl', '', 300, '', 0),
			(4, 'draft', '', '', '/j/draft-4/session.jsonl', '', 0, '', 0)`,
		`UPDATE jobs SET finished_at = 350 WHERE id = 3`,
		`INSERT INTO threads (id, job_id, name, pi_session, tmux, started_at, closed_at) VALUES
			(10, 1, 'CI', '/j/open-1/t10/session.jsonl', 'drv-open-1-t10', 110, 0),
			(11, 1, 'Docs', '/j/open-1/t11/session.jsonl', 'drv-open-1-t11', 120, 0),
			(12, 3, 'Side', '/j/shut-3/t12/session.jsonl', '', 310, 351),
			(13, 2, 'Old', '/j/plain-2/t13/session.jsonl', '', 210, 220)`,
		`INSERT INTO kv VALUES ('tab-order:1', '[10,0,11]'), ('done-tabs:3', '[12]'),
			('scan:1', '500'), ('scan-pending:1', '["c1"]'), ('scan-mentions:2', '40'), ('scan:1/t10', '70')`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first := func(job int64) *Thread {
		t.Helper()
		all, err := s.ListThreads(job)
		if err != nil {
			t.Fatal(err)
		}
		var newest *Thread
		for _, th := range all {
			if newest == nil || th.ID > newest.ID {
				newest = th
			}
		}
		return newest
	}
	kv := func(key string) string {
		v, _ := s.GetKV(key)
		return v
	}

	open := first(1)
	if open.Name != "Topic I" || open.PiSession != "/j/open-1/session.jsonl" || open.Tmux != "drv-open-1" || open.StartedAt != 100 || open.Closed() || open.AttentionAt != 9 {
		t.Fatalf("an open job's first pi is an open thread, under its tab's name, in its live session: %+v", open)
	}
	if got, want := kv("tab-order:1"), fmt.Sprintf("[10,%d,11]", open.ID); got != want {
		t.Fatalf("its tab keeps its place: %s, want %s", got, want)
	}
	if kv("scan:1/t"+strconv.FormatInt(open.ID, 10)) != "500" || kv("scan-pending:1/t"+strconv.FormatInt(open.ID, 10)) != `["c1"]` || kv("scan:1") != "" || kv("scan:1/t10") != "70" {
		t.Fatal("the scanner's place in its session moves with it")
	}

	plain := first(2)
	if plain.Name != "plain" || plain.Closed() {
		t.Fatalf("a job with no name: the tab takes the slug: %+v", plain)
	}
	if got, want := kv("tab-order:2"), fmt.Sprintf("[%d,13]", plain.ID); got != want {
		t.Fatalf("with no saved order the first pi stays first: %s, want %s", got, want)
	}
	if kv("scan-mentions:2/t"+strconv.FormatInt(plain.ID, 10)) != "40" {
		t.Fatal("the mention backfill moves with it")
	}

	shut := first(3)
	if !shut.Closed() || shut.ClosedAt < 352 || shut.Tmux != "" {
		t.Fatalf("a done job's first pi is a closed thread, closed after the rest: %+v", shut)
	}
	if got, want := kv("done-tabs:3"), fmt.Sprintf("[%d,12]", shut.ID); got != want {
		t.Fatalf("reactivate brings it back with the others: %s, want %s", got, want)
	}

	if all, _ := s.ListThreads(4); len(all) != 0 {
		t.Fatalf("a cancelled draft has no pi to move: %+v", all)
	}
	var leftover int
	s.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE pi_session != '' OR tmux != '' OR thread_name != '' OR own_attention_at != 0`).Scan(&leftover)
	if leftover != 0 {
		t.Fatalf("%d jobs still carry a pi", leftover)
	}
}

func openAt(t *testing.T, version int, stmts ...string) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for v := 0; v < version; v++ {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err := migrations[v](tx); err != nil {
			t.Fatalf("schema v%d: %v", v+1, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	for _, stmt := range append([]string{fmt.Sprintf(`PRAGMA user_version = %d`, version)}, stmts...) {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMigrateV17(t *testing.T) {
	dir := t.TempDir()
	says := func(tab, status string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, tab), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, tab, "status.json"), []byte(status), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	says("open-1/t10", `{"state":"idle","ts":160}`)
	says("open-1/t11", `{"state":"working","ts":170}`)
	says("open-1/t14", `{"state":"dialog"}`)
	says("open-1/t12", `{"state":"idle","ts":140}`)
	says("shut-3/t30", `{"state":"working","ts":340}`)
	says("draft-5/t50", `not json`)
	s := openAt(t, 16,
		`INSERT INTO jobs (id, slug, name, state, model, color, notes, lane_id, started_at, finished_at, updated_at) VALUES
			(1, 'open', 'Open', 'working', 'm', 'red', 'n', 0, 100, 0, 180),
			(2, 'parked', '', 'blocked', '', '', '', 5, 200, 0, 280),
			(3, 'shut', 'Shut', 'done', '', '', '', 0, 300, 350, 350),
			(4, 'gone', '', 'done', '', '', '', 0, 400, 450, 450),
			(5, 'draft', '', 'ready', '', '', '', 0, 0, 0, 500)`,
		`UPDATE jobs SET archived_at = 460, archived_name = 'gone-4' WHERE id = 4`,
		strings.ReplaceAll(`INSERT INTO threads (id, job_id, name, pi_session, tmux, started_at, closed_at, attention_at) VALUES
			(10, 1, 'Open', '/j/open-1/t10/session.jsonl', 'drv-open-1-t10', 100, 0, 0),
			(11, 1, 'CI', '/j/open-1/t11/session.jsonl', 'drv-open-1-t11', 110, 0, 7),
			(12, 1, 'Old', '/j/open-1/t12/session.jsonl', 'drv-open-1-t12', 120, 150, 0),
			(13, 1, 'Late', '/j/open-1/t13/session.jsonl', 'drv-open-1-t13', 130, 0, 0),
			(14, 1, 'Asking', '/j/open-1/t14/session.jsonl', 'drv-open-1-t14', 140, 0, 0),
			(20, 2, 'parked', '/j/parked-2/t20/session.jsonl', 'drv-parked-2-t20', 200, 0, 0),
			(30, 3, 'Shut', '/j/shut-3/t30/session.jsonl', 'drv-shut-3-t30', 300, 351, 0),
			(31, 3, 'Side', '/j/shut-3/t31/session.jsonl', 'drv-shut-3-t31', 310, 352, 0),
			(32, 3, 'Early', '/j/shut-3/t32/session.jsonl', 'drv-shut-3-t32', 320, 330, 0),
			(40, 4, 'gone', '/j/gone-4/t40/session.jsonl', '', 400, 451, 0),
			(50, 5, 'draft', '/j/draft-5/t50/session.jsonl', 'drv-draft-5-t50', 490, 0, 0)`, "/j/", dir+"/"),
		`INSERT INTO lanes (id, name, position) VALUES (5, 'Awaiting Review', 0), (6, 'Later', 1)`,
		`INSERT INTO board_order ("column", position, job_id) VALUES ('lane:5', 0, 2), ('working', 0, 1), ('done', 0, 3)`,
		`INSERT INTO kv VALUES ('board-columns', '["draft","lane:6","working","blocked","done","lane:5"]'),
			('tab-order:1', '[11,12,10]'), ('done-tabs:3', '[30,31]')`,
	)
	project := func(slug string) *Job {
		t.Helper()
		j, err := s.GetJobBySlug(slug)
		if err != nil {
			t.Fatalf("%s: %v", slug, err)
		}
		return j
	}
	thread := func(id int64) *Thread {
		t.Helper()
		th, err := s.GetThread(id)
		if err != nil {
			t.Fatalf("thread %d: %v", id, err)
		}
		return th
	}

	open, parked, shut, draft := project("open"), project("parked"), project("shut"), project("draft")
	if open.Closed() || open.Label != "" || open.Name != "Open" || open.Model != "m" || open.Color != "red" || open.Notes != "n" {
		t.Fatalf("an active job is an open project with what it had: %+v", open)
	}
	if parked.Closed() || parked.Label != "Awaiting Review" {
		t.Fatalf("a job parked in a column of your own carries that column's name as its label: %+v", parked)
	}
	if !shut.Closed() || shut.ClosedAt != 350 {
		t.Fatalf("a done job is a closed project: %+v", shut)
	}
	if draft.Closed() {
		t.Fatalf("a job that was never started is an open project with no threads: %+v", draft)
	}
	if got := []int64{draft.Position, open.Position, shut.Position, parked.Position}; !equalInts(got, []int64{0, 1, 2, 3}) {
		t.Fatalf("the tabs follow the board as it read, column by column: %v", got)
	}
	if arch, _ := s.ListArchivedJobs(); len(arch) != 1 || arch[0].ID != 4 {
		t.Fatalf("an archived job stays archived, apart from the projects: %+v", arch)
	}
	if active, _ := s.ListJobs(); len(active) != 4 {
		t.Fatalf("projects: %d", len(active))
	}

	if a, b := thread(10), thread(11); a.State != "blocked" || b.State != "working" || a.Archived() || b.Archived() || a.UpdatedAt != 160 || b.UpdatedAt != 170 || b.AttentionAt != 7 || a.AttentionAt != 0 || a.Tmux != "drv-open-1-t10" {
		t.Fatalf("an open tab is a card in the state its own pi last reported, since when it reported it, its pi and its ring untouched: %+v %+v", a, b)
	}
	if late, asking := thread(13), thread(14); late.State != "working" || late.UpdatedAt != 180 || asking.State != "blocked" || asking.UpdatedAt != 180 {
		t.Fatalf("a tab whose pi left no word takes its job's state, and one with no time its job's: %+v %+v", late, asking)
	}
	if th := thread(50); th.State != "ready" || th.UpdatedAt != 500 {
		t.Fatalf("a tab whose status cannot be read takes its job's state: %+v", th)
	}
	if old := thread(12); old.State != "done" || old.ArchivedAt != 150 || old.FinishedAt != 150 {
		t.Fatalf("a closed tab is an archived card, whatever its pi last said: %+v", old)
	}
	if th := thread(20); th.State != "blocked" || th.LaneID != 0 {
		t.Fatalf("a parked job's tab sits in its state's column: %+v", th)
	}
	if a, b, c := thread(30), thread(31), thread(32); a.State != "blocked" || b.State != "blocked" || a.Archived() || c.State != "done" || !c.Archived() {
		t.Fatalf("the tabs DONE closed come back when the project is reopened; the rest are archived: %+v %+v %+v", a, b, c)
	}
	if th := thread(40); th.State != "" || th.Archived() {
		t.Fatalf("an archived job's tabs are left as they are: %+v", th)
	}

	order, err := s.CardOrder(open.ID)
	if err != nil || !equalInts(order["working"], []int64{11, 13}) || !equalInts(order["blocked"], []int64{10, 14}) {
		t.Fatalf("each card is in its own state's column, in tab order: the tabs you placed, then the rest as they were opened: %v %v", order, err)
	}
	if order, _ := s.CardOrder(shut.ID); !equalInts(order["blocked"], []int64{30, 31}) {
		t.Fatalf("a closed project's cards: %v", order)
	}

	for _, j := range []*Job{open, parked, shut, draft} {
		lanes, err := s.ListLanesOf(j.ID)
		if err != nil || len(lanes) != 2 || lanes[0].Name != "Awaiting Review" || lanes[1].Name != "Later" || lanes[0].ID == 5 {
			t.Fatalf("%s gets a copy of today's columns: %+v %v", j.Slug, lanes, err)
		}
		want := fmt.Sprintf(`["draft","lane:%d","working","blocked","done","lane:%d"]`, lanes[1].ID, lanes[0].ID)
		if got, _ := s.GetKV(fmt.Sprintf("board-columns:%d", j.ID)); got != want {
			t.Fatalf("%s keeps today's column order: %s, want %s", j.Slug, got, want)
		}
	}
	if lanes, _ := s.ListLanesOf(4); len(lanes) != 0 {
		t.Fatalf("an archived job gets no columns: %+v", lanes)
	}
}

func TestCardOrder(t *testing.T) {
	s := open(t)
	if err := s.SetCardColumn(1, "working", []int64{3, 4, 3, 0}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCardColumn(2, "working", []int64{9}); err != nil {
		t.Fatal(err)
	}
	order, err := s.CardOrder(1)
	if err != nil || !equalInts(order["working"], []int64{3, 4}) {
		t.Fatalf("a column's order is its project's: %v %v", order, err)
	}
	if moved, err := s.AppendCard(1, "blocked", 3); err != nil || !moved {
		t.Fatalf("append: %v %v", moved, err)
	}
	if moved, _ := s.AppendCard(1, "blocked", 3); moved {
		t.Fatal("a card already listed in the column stays where it is")
	}
	order, _ = s.CardOrder(1)
	if !equalInts(order["working"], []int64{4}) || !equalInts(order["blocked"], []int64{3}) {
		t.Fatalf("a card is in one column: %v", order)
	}
	if other, _ := s.CardOrder(2); !equalInts(other["working"], []int64{9}) {
		t.Fatalf("another project's order is untouched: %v", other)
	}
	if err := s.RemoveCard(1, 4); err != nil {
		t.Fatal(err)
	}
	if order, _ = s.CardOrder(1); len(order["working"]) != 0 {
		t.Fatalf("removed: %v", order)
	}
}

func equalInts(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestThreadCardFields(t *testing.T) {
	s := open(t)
	j := &Job{Slug: "p"}
	s.CreateJob(j)
	th := &Thread{JobID: j.ID, Name: "A", State: "working", Model: "m", Color: "red", LaneID: 3, CreatedAt: 50}
	if _, err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetThread(th.ID)
	if got.State != "working" || got.Model != "m" || got.Color != "red" || got.LaneID != 3 || got.UpdatedAt != 50 || got.Archived() {
		t.Fatalf("a card's fields are kept: %+v", got)
	}

	if moved, err := s.MoveThreadState(th.ID, "blocked", "done", nil); err != nil || moved {
		t.Fatalf("a move from a state the card is not in does nothing: %v %v", moved, err)
	}
	moved, err := s.MoveThreadState(th.ID, "working", "blocked", map[string]any{"attention_at": int64(9)})
	got, _ = s.GetThread(th.ID)
	if err != nil || !moved || got.State != "blocked" || got.AttentionAt != 9 || got.UpdatedAt <= 50 {
		t.Fatalf("a move from the state it is in: %v %v %+v", moved, err, got)
	}

	s.UpdateThreadFields(th.ID, map[string]any{"updated_at": int64(60)})
	if err := s.SetThreadAttention(th.ID, 0); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetThread(th.ID); got.AttentionAt != 0 || got.UpdatedAt != 60 {
		t.Fatalf("clearing the ring does not touch the card's age: %+v", got)
	}
	s.UpdateThreadFields(th.ID, map[string]any{"name": "B"})
	if got, _ = s.GetThread(th.ID); got.Name != "B" || got.UpdatedAt <= 60 {
		t.Fatalf("an edit stamps the card: %+v", got)
	}
}

func TestProjects(t *testing.T) {
	s := open(t)
	a := &Job{Slug: "a", Label: "first"}
	b := &Job{Slug: "b"}
	s.CreateJob(a)
	s.CreateJob(b)
	if got, _ := s.GetJobByID(a.ID); got.Label != "first" || got.Position != 0 || a.Position != 0 {
		t.Fatalf("a project keeps its label: %+v", got)
	}
	if got, _ := s.GetJobByID(b.ID); got.Position != 1 || b.Position != 1 {
		t.Fatalf("a new project goes last: %+v", got)
	}

	lane, _ := s.AddLaneTo(a.ID, "later")
	other, _ := s.AddLaneTo(b.ID, "later")
	parked := &Thread{JobID: a.ID, Name: "parked", State: "working", LaneID: lane.ID}
	s.CreateThread(parked)
	s.AppendCard(a.ID, LaneColumn(lane.ID), parked.ID)
	s.SetKV("board-columns:"+strconv.FormatInt(a.ID, 10), `["done"]`)

	freed, err := s.DeleteLane(lane.ID)
	if err != nil || !equalInts(freed, []int64{parked.ID}) {
		t.Fatalf("removing a column answers the cards it held: %v %v", freed, err)
	}
	if got, _ := s.GetThread(parked.ID); got.LaneID != 0 {
		t.Fatalf("its cards are no longer parked: %+v", got)
	}
	if order, _ := s.CardOrder(a.ID); len(order[LaneColumn(lane.ID)]) != 0 {
		t.Fatalf("its order is forgotten: %v", order)
	}

	again, _ := s.AddLaneTo(a.ID, "again")
	s.AppendCard(a.ID, "working", parked.ID)
	if err := s.DeleteJob(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetLane(again.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a deleted project's columns go with it: %v", err)
	}
	if order, _ := s.CardOrder(a.ID); len(order) != 0 {
		t.Fatalf("and its card order: %v", order)
	}
	if _, err := s.GetKV("board-columns:" + strconv.FormatInt(a.ID, 10)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("and its saved columns: %v", err)
	}
	if _, err := s.GetThread(parked.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("and its threads: %v", err)
	}
	if lanes, _ := s.ListLanesOf(b.ID); len(lanes) != 1 || lanes[0].ID != other.ID {
		t.Fatalf("another project's columns stay: %v", lanes)
	}
}
