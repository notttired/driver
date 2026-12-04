package api

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"driver/internal/jobs"
	"driver/internal/store"
)

func TestBoardProjects(t *testing.T) {
	f := newFixture(t, false)
	if b := f.board(""); len(b.Projects) != 0 || b.Project != "" || len(b.Threads) != 0 || strings.Join(b.Columns, " ") != "draft working blocked done" || b.Contract != Contract {
		t.Fatalf("a board with no project yet: %+v", b)
	}
	multi, other, shut := f.project("Multi"), f.project("Other"), f.project("Shut")
	name, label, color, model := "Multi", "In review", "blue", "opus"
	multi, _ = f.svc.EditProject(multi, jobs.ProjectEdit{Name: &name, Label: &label, Color: &color, Model: &model})
	f.svc.SetNotes(multi, "remember")
	lane, _ := f.svc.AddLane(multi, "Later")
	a := f.stored(multi, store.Thread{Name: "A", State: "working", StartedAt: 1, Model: "sonnet", Color: "red", IssueURL: "https://github.com/o/r/issues/7"})
	b := f.stored(multi, store.Thread{Name: "B", State: "blocked", StartedAt: 1, AttentionAt: 5})
	f.stored(multi, store.Thread{Name: "C", State: "ready", StartedAt: 1})
	f.stored(multi, store.Thread{Name: "D", State: ""})
	f.stored(multi, store.Thread{Name: "E", State: "done", Outcome: "accepted", FinishedAt: 9})
	f.stored(multi, store.Thread{Name: "F", State: "blocked", LaneID: lane.ID})
	f.stored(multi, store.Thread{Name: "G", State: "done", ArchivedAt: 20})
	f.stored(multi, store.Thread{Name: "H", State: "done", ArchivedAt: 30, OpenedFrom: a.ID})
	f.stored(other, store.Thread{Name: "X", State: "blocked", AttentionAt: 6})
	f.stored(other, store.Thread{Name: "Y", State: "blocked"})
	f.stored(shut, store.Thread{Name: "Z", State: "working", AttentionAt: 7})
	f.st.SetCardColumn(multi.ID, "blocked", []int64{b.ID})
	shut, _ = f.svc.Lookup("shut")
	if err := f.svc.CloseProject(shut); err != nil {
		t.Fatal(err)
	}

	got := f.board("multi")
	if len(got.Projects) != 2 || got.Closed != 1 {
		t.Fatalf("a tab for each open project: %+v closed %d", got.Projects, got.Closed)
	}
	if p := got.Projects[0]; p.Slug != "multi" || p.Name != "Multi" || p.Label != "In review" || p.Color != "blue" || p.Model != "opus" || p.Dir != f.work || !p.HasNotes ||
		p.Counts["draft"] != 2 || p.Counts["working"] != 1 || p.Counts["blocked"] != 1 || p.Counts["done"] != 1 || !p.Attention {
		t.Fatalf("the project in view: its cards counted by the state column they sit in, parked and archived ones left out: %+v", p)
	}
	if p := got.Projects[1]; p.Slug != "other" || p.Counts["blocked"] != 2 || p.Counts["working"] != 0 || !p.Attention || p.HasNotes {
		t.Fatalf("another project's counts and ring: %+v", p)
	}
	if got.Project != "multi" || shown(got) != "C D A B E F" {
		t.Fatalf("the cards are the named project's alone, column by column: %s %q", got.Project, shown(got))
	}
	if n := len(got.Threads); n != 8 || got.Threads[6].Name != "H" || !got.Threads[6].Archived || got.Threads[7].Name != "G" || got.Threads[6].From != a.ID {
		t.Fatalf("archived cards come last, the one archived last first: %+v", got.Threads[6:])
	}
	if len(got.Lanes) != 1 || got.Lanes[0].Name != "Later" || strings.Join(got.Columns, " ") != "draft working blocked done lane:"+jsonInt(lane.ID) {
		t.Fatalf("the project's own columns: %+v %v", got.Lanes, got.Columns)
	}
	cards := cardsOf(got)
	if c := cards[a.ID]; c.State != "working" || !c.Opened || c.Model != "sonnet" || c.Color != "red" || c.Issue != "https://github.com/o/r/issues/7" || c.Attention || c.Pi == nil {
		t.Fatalf("a working card: %+v", c)
	}
	if c := cards[b.ID]; c.State != "blocked" || !c.Attention || c.Pi == nil || c.Pi.Reason != "exited" {
		t.Fatalf("a waiting card with its ring: %+v", c)
	}
	for _, c := range got.Threads {
		switch c.Name {
		case "C":
			if c.State != "draft" || !c.Opened {
				t.Fatalf("an open draft: %+v", c)
			}
		case "D":
			if c.State != "draft" || c.Opened || c.Pi != nil {
				t.Fatalf("a draft that is not started: %+v", c)
			}
		case "E":
			if c.State != "done" || c.Outcome != "accepted" || c.FinishedAt != 9 || c.Pi != nil || c.Live {
				t.Fatalf("a done card: %+v", c)
			}
		case "F":
			if c.State != "blocked" || c.Lane != lane.ID {
				t.Fatalf("a parked card: %+v", c)
			}
		}
	}

	if got := f.board("other"); got.Project != "other" || shown(got) != "X Y" || len(got.Lanes) != 0 || strings.Join(got.Columns, " ") != "draft working blocked done" || len(got.Projects) != 2 {
		t.Fatalf("another project has its own cards and columns: %+v", got)
	}
	for _, slug := range []string{"", "nope", "shut"} {
		if got := f.board(slug); got.Project != "multi" {
			t.Fatalf("project %q is not open: the first open project is served, got %q", slug, got.Project)
		}
	}
	if code := f.call(http.MethodPost, "/api/board", "{}", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST board: %d", code)
	}
}

func TestBoardRetryable(t *testing.T) {
	f := newFixture(t, true)
	j := f.project("Multi")
	put := func(name, state, last string, live bool) *store.Thread {
		t.Helper()
		th := f.stored(j, store.Thread{Name: name, State: state, StartedAt: 1})
		os.WriteFile(th.PiSession, []byte(sessionHeader+userTurn+last), 0o644)
		f.says(th, "idle")
		if live {
			sess := jobs.ThreadSessionName(j, th)
			if err := f.svc.Tmux.NewSession(sess, f.work, name, j.Slug, "sleep 60"); err != nil {
				t.Fatal(err)
			}
			f.st.UpdateThreadFields(th.ID, map[string]any{"tmux": sess})
		}
		return th
	}
	ids := map[string]int64{
		"failed":        put("failed", "blocked", failedTurn, true).ID,
		"waiting":       put("waiting", "blocked", answeredTurn, true).ID,
		"exited":        put("exited", "blocked", answeredTurn, false).ID,
		"exited-failed": put("exited-failed", "blocked", failedTurn, false).ID,
		"busy":          put("busy", "working", failedTurn, false).ID,
	}
	cards := cardsOf(f.board("multi"))
	for name, want := range map[string]struct {
		retryable     bool
		state, errMsg string
	}{
		"failed":        {true, "idle", "Connection error."},
		"waiting":       {false, "idle", ""},
		"exited":        {true, "exited", ""},
		"exited-failed": {true, "exited", "Connection error."},
		"busy":          {false, "", ""},
	} {
		c := cards[ids[name]]
		state, errMsg := "", ""
		if c.Pi != nil && c.State == "blocked" {
			state, errMsg = c.Pi.State, c.Pi.Error
		}
		if c.Retryable != want.retryable || state != want.state || errMsg != want.errMsg {
			t.Errorf("%s: retryable=%v pi=%+v", name, c.Retryable, c.Pi)
		}
	}
}

func TestBoardRings(t *testing.T) {
	f := newFixture(t, false)
	j := f.project("Multi")
	ci := f.stored(j, store.Thread{Name: "CI", State: "working", StartedAt: 1, UpdatedAt: 100})
	docs := f.stored(j, store.Thread{Name: "Docs", State: "working", StartedAt: 1})
	rings := func() (tab bool, cards map[int64]bool) {
		t.Helper()
		b := f.board("multi")
		cards = map[int64]bool{}
		for _, c := range b.Threads {
			cards[c.ID] = c.Attention
		}
		return b.Projects[0].Attention, cards
	}
	if tab, cards := rings(); tab || cards[ci.ID] || cards[docs.ID] {
		t.Fatalf("no rings yet: tab %v cards %v", tab, cards)
	}
	f.st.SetThreadAttention(ci.ID, 5)
	f.st.SetThreadAttention(docs.ID, 6)
	if tab, cards := rings(); !tab || !cards[ci.ID] || !cards[docs.ID] {
		t.Fatalf("a ringing card rings its project's tab: tab %v cards %v", tab, cards)
	}
	if code := f.call(http.MethodPost, "/api/job/seen", on("multi", ci), nil); code != http.StatusOK {
		t.Fatalf("seen: %d", code)
	}
	if tab, cards := rings(); !tab || cards[ci.ID] || !cards[docs.ID] {
		t.Fatalf("seen takes only that card's ring; the tab rings while another does: tab %v cards %v", tab, cards)
	}
	if got := f.reload(ci); got.UpdatedAt != 100 {
		t.Fatalf("looking at a card leaves its age: %+v", got)
	}
	f.call(http.MethodPost, "/api/job/seen", on("multi", docs), nil)
	if tab, cards := rings(); tab || cards[docs.ID] {
		t.Fatalf("every card seen: tab %v cards %v", tab, cards)
	}
	if code := f.call(http.MethodPost, "/api/job/seen", `{"slug":"multi","thread":99}`, nil); code != http.StatusNotFound {
		t.Fatalf("seen on an unknown thread: %d", code)
	}
	if code := f.call(http.MethodPost, "/api/job/seen", `{"slug":"multi"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("seen needs a thread: %d", code)
	}
	if code := f.call(http.MethodPost, "/api/job/seen", `{"slug":"nope","thread":1}`, nil); code != http.StatusNotFound {
		t.Fatalf("seen on an unknown project: %d", code)
	}
}
