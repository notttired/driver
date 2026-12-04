package jobs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"driver/internal/store"
)

func slugsOf(projects []*store.Job) string {
	out := make([]string, len(projects))
	for i, j := range projects {
		out[i] = j.Slug
	}
	return strings.Join(out, " ")
}

func TestProjects(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	work := t.TempDir()
	svc := &Service{Store: st, Cfg: Config{Home: t.TempDir(), DefaultDir: work}, Tmux: NewTmux()}

	first, err := svc.CreateProject("  My   Project ", "", " sonnet ", nil)
	if err != nil || first.Slug != "my-project" || first.Name != "My Project" || first.Dir != work || first.Model != "sonnet" || first.Closed() {
		t.Fatalf("create: %+v %v", first, err)
	}
	if _, err := svc.CreateProject(strings.Repeat("x", MaxNameLen+1), "", "", nil); !errors.Is(err, ErrBadInput) {
		t.Fatalf("a long name: %v", err)
	}
	if _, err := svc.CreateProject("Nowhere", filepath.Join(work, "gone"), "", nil); !IsRefusal(err) {
		t.Fatalf("a folder that is not there: %v", err)
	}
	twin, _ := svc.CreateProject("my project", "", "", nil)
	if twin.Slug != "my-project-2" {
		t.Fatalf("a name already in use gets a slug of its own: %+v", twin)
	}
	unnamed, _ := svc.CreateProject(" ", "", "", nil)
	if unnamed.Name != "project 3" || unnamed.Slug != "project-3" || unnamed.Dir != work {
		t.Fatalf("with no name it is project N in the default folder: %+v", unnamed)
	}
	if open, _ := svc.Projects(); slugsOf(open) != "my-project my-project-2 project-3" {
		t.Fatalf("a new project goes last: %s", slugsOf(open))
	}

	later, _ := svc.AddLane(first, "Later")
	review, _ := svc.AddLane(first, "Review")
	if err := svc.SetColumns(first, []string{store.LaneColumn(review.ID), "done", "nope", "draft"}); err != nil {
		t.Fatal(err)
	}
	like, err := svc.CreateProject("Like", "", "", first)
	if err != nil {
		t.Fatal(err)
	}
	lanes, _ := st.ListLanesOf(like.ID)
	if len(lanes) != 2 || lanes[0].Name != "Later" || lanes[1].Name != "Review" || lanes[0].ID == later.ID {
		t.Fatalf("a new project has columns of its own named as the source's: %+v", lanes)
	}
	columns, _ := svc.Columns(like)
	if want := []string{store.LaneColumn(lanes[1].ID), "done", "draft", "working", "blocked", store.LaneColumn(lanes[0].ID)}; strings.Join(columns, " ") != strings.Join(want, " ") {
		t.Fatalf("in the same order: %v want %v", columns, want)
	}
	if cards, _ := st.ListThreads(like.ID); len(cards) != 0 {
		t.Fatalf("and no cards: %+v", cards)
	}
	if _, err := svc.AddLane(like, "Only here"); err != nil {
		t.Fatal(err)
	}
	if lanes, _ := st.ListLanesOf(first.ID); len(lanes) != 2 {
		t.Fatalf("a column added to one project is not on another: %+v", lanes)
	}
	if columns, _ := svc.Columns(unnamed); strings.Join(columns, " ") != "draft working blocked done" {
		t.Fatalf("a project made from no other has the four columns: %v", columns)
	}

	name, label, color, model := "Renamed", " In   review ", "blue", "opus"
	edited, err := svc.EditProject(first, ProjectEdit{Name: &name, Label: &label, Color: &color, Model: &model})
	if err != nil || edited.Slug != "renamed" || edited.Name != "Renamed" || edited.Label != "In review" || edited.Color != "blue" || edited.Model != "opus" {
		t.Fatalf("edit: %+v %v", edited, err)
	}
	if _, err := svc.Lookup("my-project"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the slug follows the name: %v", err)
	}
	same, err := svc.EditProject(edited, ProjectEdit{Name: &name})
	if err != nil || same.Rev != edited.Rev {
		t.Fatalf("an edit that changes nothing writes nothing: %+v %v", same, err)
	}
	empty, bad, long := " ", "mauve", strings.Repeat("x", MaxLabelLen+1)
	if _, err := svc.EditProject(edited, ProjectEdit{Name: &empty}); !IsRefusal(err) {
		t.Fatalf("a project keeps a name: %v", err)
	}
	if _, err := svc.EditProject(edited, ProjectEdit{Color: &bad}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("an unknown colour: %v", err)
	}
	if _, err := svc.EditProject(edited, ProjectEdit{Label: &long}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("a long label: %v", err)
	}
	none := ""
	if cleared, err := svc.EditProject(edited, ProjectEdit{Label: &none, Color: &none}); err != nil || cleared.Label != "" || cleared.Color != "" || cleared.Name != "Renamed" {
		t.Fatalf("clearing the label and the colour leaves the rest: %+v %v", cleared, err)
	}

	if err := svc.SetProjectOrder([]string{"like", "nope", "renamed", "like"}); err != nil {
		t.Fatal(err)
	}
	if open, _ := svc.Projects(); slugsOf(open) != "like renamed my-project-2 project-3" {
		t.Fatalf("the tabs take the order given, the rest after: %s", slugsOf(open))
	}
}

func TestCloseReopenDelete(t *testing.T) {
	svc, st, work := threadsFixture(t)
	d := NewDaemon(svc)
	tick := tickOf(t, svc, d)
	j, _ := svc.CreateProject("Multi", work, "", nil)
	if err := svc.CloseProject(j); !IsRefusal(err) {
		t.Fatalf("the last open project refuses to close: %v", err)
	}
	if err := svc.DeleteProject(j); !IsRefusal(err) {
		t.Fatalf("an open project refuses to be deleted: %v", err)
	}
	if _, err := svc.LastClosed(); !IsRefusal(err) {
		t.Fatalf("nothing is closed: %v", err)
	}
	other, _ := svc.CreateProject("Other", work, "", nil)
	busy, waiting, draft := startThread(t, svc, j, "busy", ""), startThread(t, svc, j, "waiting", ""), startThread(t, svc, j, "draft", "")
	finished := startThread(t, svc, j, "finished", "")
	os.WriteFile(busy.PiSession, []byte(threadHeader+threadUser), 0o644)
	os.WriteFile(waiting.PiSession, []byte(threadHeader+threadUser+threadAnswer), 0o644)
	piSays(busy, "working")
	piSays(waiting, "working")
	tick()
	piSays(waiting, "idle")
	tick()
	tick()
	if err := svc.DoneThread(j, finished); err != nil {
		t.Fatal(err)
	}
	lane, _ := svc.AddLane(j, "Later")
	svc.SetLane(j, draft, lane.ID)
	before, _ := st.CardOrder(j.ID)
	sessions := map[int64]string{}
	for _, th := range []*store.Thread{busy, waiting, draft} {
		sessions[th.ID] = reload(t, st, th).Tmux
		os.Remove(filepath.Join(filepath.Dir(th.PiSession), "argv"))
	}

	if err := svc.CloseProject(j); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "its pis to close", func() bool {
		svc.Tmux.Invalidate()
		for _, sess := range sessions {
			if svc.Tmux.HasSession(sess) {
				return false
			}
		}
		return true
	})
	j, _ = svc.Lookup("multi")
	if open, _ := svc.Projects(); !j.Closed() || slugsOf(open) != "other" {
		t.Fatalf("a closed project is off the tab row: %+v %s", j, slugsOf(open))
	}
	if err := svc.CloseProject(j); !IsRefusal(err) {
		t.Fatalf("closing twice: %v", err)
	}
	if err := svc.CloseProject(other); !IsRefusal(err) {
		t.Fatalf("the last open project refuses to close: %v", err)
	}
	tick()
	tick()
	if got := reload(t, st, busy); got.State != "working" || got.AttentionAt != 0 {
		t.Fatalf("the tick leaves a closed project's threads as they were: %+v", got)
	}
	if _, err := svc.NewThread(j, "late", ""); !IsRefusal(err) {
		t.Fatalf("a closed project takes no new thread: %v", err)
	}
	if last, err := svc.LastClosed(); err != nil || last.ID != j.ID {
		t.Fatalf("the project closed last: %+v %v", last, err)
	}

	if err := svc.ReopenProject(other); !IsRefusal(err) {
		t.Fatalf("reopening an open project: %v", err)
	}
	if err := svc.ReopenProject(j); err != nil {
		t.Fatal(err)
	}
	argv := func(th *store.Thread) string { return readFile(filepath.Join(filepath.Dir(th.PiSession), "argv")) }
	for _, th := range []*store.Thread{busy, waiting, draft} {
		waitFor(t, th.Name+"'s pi to come back", func() bool { return argv(th) != "" })
	}
	if args := argv(busy); !strings.Contains(args, "--session\n"+busy.PiSession+"\n") || !strings.HasSuffix(args, "--\ncontinue\n") {
		t.Fatalf("a thread closed mid-turn goes on with it:\n%s", args)
	}
	if args := argv(waiting); !strings.Contains(args, "--session\n"+waiting.PiSession+"\n") || strings.Contains(args, "continue") {
		t.Fatalf("a thread that waited on you comes back at its prompt:\n%s", args)
	}
	if argv(finished) != "" && svc.Tmux.HasSession(reload(t, st, finished).Tmux) {
		t.Fatal("a done thread stays closed")
	}
	j, _ = svc.Lookup("multi")
	if open, _ := svc.Projects(); j.Closed() || slugsOf(open) != "multi other" {
		t.Fatalf("reopened, in its old place: %+v %s", j, slugsOf(open))
	}
	after, _ := st.CardOrder(j.ID)
	for column, ids := range before {
		if !equalIDs(after[column], ids) {
			t.Fatalf("the same cards in the same columns: %v → %v", before, after)
		}
	}
	tick()
	if got := reload(t, st, busy); got.State != "working" || svc.Tmux.PaneDead(got.Tmux) {
		t.Fatalf("the working thread's pi is running: %+v", got)
	}
	if got := reload(t, st, waiting); got.State != "blocked" || svc.Tmux.PaneDead(got.Tmux) {
		t.Fatalf("the waiting thread waits: %+v", got)
	}
	if got := reload(t, st, draft); got.State != "ready" || got.LaneID != lane.ID {
		t.Fatalf("the draft is where it was parked: %+v", got)
	}

	root := svc.Cfg.FreshJobDir(j)
	if err := svc.CloseProject(j); err != nil {
		t.Fatal(err)
	}
	j, _ = svc.Lookup("multi")
	if err := svc.DeleteProject(j); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Lookup("multi"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("its folder under the jobs dir goes with it: %v", err)
	}
	if _, err := os.Stat(work); err != nil {
		t.Fatalf("the folder it worked in stays: %v", err)
	}
	if lanes, _ := st.ListLanesOf(j.ID); len(lanes) != 0 {
		t.Fatalf("its columns go with it: %+v", lanes)
	}
}
