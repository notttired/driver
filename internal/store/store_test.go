package store

import (
	"database/sql"
	"errors"
	"fmt"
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

func TestLinks(t *testing.T) {
	s := open(t)
	id, _ := s.CreateJob(&Job{Slug: "l"})
	l1, created, err := s.AddLink(id, "github_pr", "https://github.com/o/r/pull/1")
	if err != nil || !created || l1.ID == 0 || l1.Kind != "github_pr" {
		t.Fatalf("add: %v %v %+v", err, created, l1)
	}
	l1b, created, err := s.AddLink(id, "github_pr", "https://github.com/o/r/pull/1")
	if err != nil || created || l1b.ID != l1.ID {
		t.Fatalf("idempotent add: %v %v %+v", err, created, l1b)
	}
	l2, _, _ := s.AddLink(id, "url", "https://example.com")
	if err := s.SetLinkStatus(l1.ID, "open", 100); err != nil {
		t.Fatal(err)
	}
	ls, _ := s.ListLinks(id)
	if len(ls) != 2 || ls[0].Kind != "url" || ls[0].URL != "https://example.com" || ls[1].Status != "open" || ls[1].StatusAt != 100 {
		t.Fatalf("list: %+v %+v", ls[0], ls[1])
	}
	stale, _ := s.StalePRLinks(50, 3)
	if len(stale) != 0 {
		t.Fatalf("stale: %d", len(stale))
	}
	stale, _ = s.StalePRLinks(200, 3)
	if len(stale) != 1 {
		t.Fatalf("stale: %d", len(stale))
	}
	if err := s.RemoveLink(id, l2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveLink(id, l2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("remove twice: %v", err)
	}
	if err := s.RemoveLink(id+1, l1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("remove under another job: %v", err)
	}
	all, _ := s.ListAllLinks()
	if len(all[id]) != 1 {
		t.Fatalf("all: %d", len(all[id]))
	}
	// cascade on delete
	if err := s.DeleteJob(id); err != nil {
		t.Fatal(err)
	}
	all, _ = s.ListAllLinks()
	if len(all) != 0 {
		t.Fatalf("links must cascade: %v", all)
	}
}

func TestLinkOrderAndPins(t *testing.T) {
	s := open(t)
	id, _ := s.CreateJob(&Job{Slug: "order"})
	other, _ := s.CreateJob(&Job{Slug: "other"})
	add := func(url string, mentions ...[2]string) *Link {
		t.Helper()
		l, _, err := s.AddLink(id, "url", url)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range mentions {
			if err := s.AddMention(l.ID, m[0], m[1]); err != nil {
				t.Fatal(err)
			}
		}
		return l
	}
	add("https://pi.io/oldest", [2]string{"e1", "assistant"})
	add("https://pi.io/thrice", [2]string{"e1", "assistant"}, [2]string{"e2", "assistant"}, [2]string{"e2", "assistant"}, [2]string{"e3", "assistant"})
	add("https://you.io/said", [2]string{"e4", "user"})
	opened := add("https://pi.io/opened", [2]string{"e5", "assistant"})
	add("https://pi.io/pinned", [2]string{"e6", "assistant"})
	add("https://pi.io/newest", [2]string{"e7", "toolResult"})

	if ok, err := s.PinLink(id, "https://pi.io/opened", 500); err != nil || !ok {
		t.Fatalf("pin: %v %v", ok, err)
	}
	if ok, err := s.PinLink(id, "https://pi.io/pinned", 600); err != nil || !ok {
		t.Fatalf("pin: %v %v", ok, err)
	}
	if ok, err := s.PinLink(id, "https://not.linked/x", 500); err != nil || ok {
		t.Fatalf("pin of a URL the job does not have: %v %v", ok, err)
	}
	if ok, err := s.PinLink(other, "https://pi.io/opened", 500); err != nil || ok {
		t.Fatalf("pin under another job: %v %v", ok, err)
	}

	read := func(ls []*Link) string {
		var out []string
		for _, l := range ls {
			out = append(out, fmt.Sprintf("%s %d yours=%v pinned=%d", l.URL, l.Mentions, l.Yours, l.PinnedAt))
		}
		return strings.Join(out, "\n")
	}
	want := strings.Join([]string{
		"https://pi.io/pinned 1 yours=false pinned=600",
		"https://pi.io/opened 1 yours=false pinned=500",
		"https://pi.io/newest 1 yours=false pinned=0",
		"https://you.io/said 1 yours=true pinned=0",
		"https://pi.io/thrice 3 yours=false pinned=0",
		"https://pi.io/oldest 1 yours=false pinned=0",
	}, "\n")
	ls, _ := s.ListLinks(id)
	if got := read(ls); got != want {
		t.Fatalf("order:\n%s\nwant:\n%s", got, want)
	}
	all, _ := s.ListAllLinks()
	if got := read(all[id]); got != want {
		t.Fatalf("board order:\n%s\nwant:\n%s", got, want)
	}
	if l, err := s.GetLink(id, opened.ID); err != nil || l.PinnedAt != 500 || l.Mentions != 1 {
		t.Fatalf("get: %+v %v", l, err)
	}
	if _, err := s.PinLink(id, "https://pi.io/opened", 700); err != nil {
		t.Fatal(err)
	}
	if ls, _ := s.ListLinks(id); ls[0].URL != "https://pi.io/opened" || ls[1].URL != "https://pi.io/pinned" {
		t.Fatalf("a link pinned again goes back on top:\n%s", read(ls))
	}

	if err := s.UnpinLink(id, opened.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.UnpinLink(other, opened.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unpin under another job: %v", err)
	}
	ls, _ = s.ListLinks(id)
	if ls[0].URL != "https://pi.io/pinned" || ls[1].URL != "https://pi.io/newest" || ls[2].URL != "https://pi.io/opened" || ls[2].PinnedAt != 0 {
		t.Fatalf("after unpin:\n%s", read(ls))
	}

	if err := s.RemoveLink(id, opened.ID); err != nil {
		t.Fatal(err)
	}
	again := add("https://pi.io/opened")
	if l, _ := s.GetLink(id, again.ID); l.Mentions != 0 || l.PinnedAt != 0 {
		t.Fatalf("a removed link comes back without its mentions or pin: %+v", l)
	}
}

// TestMigrateV3 upgrades a v2 database by hand: the label column goes, the
// links stay, the scan offsets are forgotten and other kv rows are kept.
func TestCopyLinks(t *testing.T) {
	s := open(t)
	from, _ := s.CreateJob(&Job{Slug: "from"})
	to, _ := s.CreateJob(&Job{Slug: "to"})
	pr, _, _ := s.AddLink(from, "github_pr", "https://github.com/o/r/pull/7")
	if err := s.SetLinkStatus(pr.ID, "merged", 100); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"u1", "user"}, {"a1", "assistant"}} {
		if err := s.AddMention(pr.ID, m[0], m[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PinLink(from, pr.URL, 300); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddLink(from, "url", "https://example.com/doc"); err != nil {
		t.Fatal(err)
	}
	// the copy already has one of them: that one is left alone, not doubled
	if _, _, err := s.AddLink(to, "url", "https://example.com/doc"); err != nil {
		t.Fatal(err)
	}
	n, err := s.CopyLinks(from, to)
	if err != nil || n != 1 {
		t.Fatalf("copy: %d %v", n, err)
	}
	ls, _ := s.ListLinks(to)
	if len(ls) != 2 {
		t.Fatalf("copied links: %d", len(ls))
	}
	byURL := map[string]*Link{}
	for _, l := range ls {
		byURL[l.URL] = l
	}
	got := byURL["https://github.com/o/r/pull/7"]
	if got == nil || got.Kind != "github_pr" || got.Status != "merged" || got.StatusAt != 100 || got.CreatedAt != pr.CreatedAt || got.JobID != to ||
		got.Mentions != 2 || !got.Yours || got.PinnedAt != 300 {
		t.Fatalf("copied PR link: %+v", got)
	}
	if ls, _ := s.ListLinks(from); ls[0].Mentions != 2 {
		t.Fatalf("the original keeps its mentions: %+v", ls[0])
	}
	if n, err := s.CopyLinks(from, to); err != nil || n != 0 {
		t.Fatalf("second copy: %d %v", n, err)
	}
	// the original keeps its own rows
	if ls, _ := s.ListLinks(from); len(ls) != 2 {
		t.Fatalf("original links: %d", len(ls))
	}
	if n, err := s.CopyLinks(to+99, to); err != nil || n != 0 {
		t.Fatalf("copy from nothing: %d %v", n, err)
	}
}

func TestMoveLink(t *testing.T) {
	s := open(t)
	id, _ := s.CreateJob(&Job{Slug: "move"})
	other, _ := s.CreateJob(&Job{Slug: "other"})
	pr, _, _ := s.AddLink(id, "github_pr", "https://github.com/o/r/pull/7")
	frag, _, _ := s.AddLink(id, "github_pr", "https://github.com/o/r/pull/7#discussion_r1")
	files, _, _ := s.AddLink(id, "github", "https://github.com/o/r/pull/8/files")
	for _, m := range []struct {
		link        int64
		entry, role string
	}{{pr.ID, "a1", "assistant"}, {frag.ID, "a1", "assistant"}, {frag.ID, "u1", "user"}} {
		if err := s.AddMention(m.link, m.entry, m.role); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetLinkStatus(pr.ID, "open", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PinLink(id, frag.URL, 300); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE links SET created_at = 10 WHERE id = ?`, frag.ID); err != nil {
		t.Fatal(err)
	}

	if err := s.MoveLink(id, files.ID, "https://github.com/o/r/pull/8", "github_pr"); err != nil {
		t.Fatal(err)
	}
	if l, err := s.GetLink(id, files.ID); err != nil || l.URL != "https://github.com/o/r/pull/8" || l.Kind != "github_pr" {
		t.Fatalf("moved to a URL the job has no link at: %+v %v", l, err)
	}
	if err := s.MoveLink(id, frag.ID, pr.URL, "github_pr"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetLink(id, frag.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("moved onto a link the job has: the moved one must go: %v", err)
	}
	if l, _ := s.GetLink(id, pr.ID); l.Mentions != 2 || !l.Yours || l.PinnedAt != 300 || l.CreatedAt != 10 || l.Status != "open" || l.StatusAt != 100 {
		t.Fatalf("the link moved onto keeps every mention, the earlier arrival and the later pin: %+v", l)
	}
	if ls, _ := s.ListLinks(id); len(ls) != 2 {
		t.Fatalf("links after the moves: %d", len(ls))
	}
	if err := s.MoveLink(other, pr.ID, "https://example.com", "url"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("move under another job: %v", err)
	}
}

func TestLinkSeenAt(t *testing.T) {
	s := open(t)
	id, _ := s.CreateJob(&Job{Slug: "seen"})
	l, _, _ := s.AddLink(id, "url", "https://e.com/x")
	for _, at := range []int64{500, 900, 0} {
		if err := s.LinkSeenAt(l.ID, at); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.GetLink(id, l.ID); got.CreatedAt != 500 {
		t.Fatalf("a link arrives with its earliest sighting: %d", got.CreatedAt)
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
	ls, _ := s.ListLinks(4)
	if len(ls) != 1 || ls[0].URL != "https://e.com/x" || ls[0].Kind != "url" {
		t.Fatalf("links after migration: %+v", ls)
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
	ls, _ := s.ListLinks(3)
	if len(ls) != 1 || ls[0].URL != "https://e.com/kept" || ls[0].Mentions != 0 || ls[0].Yours || ls[0].PinnedAt != 0 {
		t.Fatalf("links after migration: %+v", ls)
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

	freed, err := s.DeleteLane(later.ID)
	if err != nil || len(freed) != 2 {
		t.Fatalf("delete: %v %v", freed, err)
	}
	if _, err := s.DeleteLane(later.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	for _, id := range []int64{a, b} {
		if got, _ := s.GetJobByID(id); got.LaneID != 0 {
			t.Fatalf("job %d still in the deleted lane: %+v", id, got)
		}
	}
	order, _ = s.GetBoardOrder()
	if len(order[LaneColumn(later.ID)]) != 0 {
		t.Fatalf("deleted lane still ordered: %v", order)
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
