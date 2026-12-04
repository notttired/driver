package jobs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"driver/internal/pi"
	"driver/internal/store"
)

func TestCardColumns(t *testing.T) {
	svc, st, work := threadsFixture(t)
	d := NewDaemon(svc)
	tick := tickOf(t, svc, d)
	j, _ := svc.CreateProject("Multi", work, "", nil)
	other, _ := svc.CreateProject("Other", work, "", nil)
	a, b := startThread(t, svc, j, "A", ""), startThread(t, svc, j, "B", "")
	x, y := startThread(t, svc, other, "X", ""), startThread(t, svc, other, "Y", "")
	lane, err := svc.AddLane(j, " Later ")
	if err != nil || lane.Name != "Later" {
		t.Fatalf("add a column: %+v %v", lane, err)
	}
	foreign, _ := svc.AddLane(other, "Later")

	if err := svc.SetLane(j, a, foreign.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another project's column is not this project's: %v", err)
	}
	if err := svc.SetLane(j, a, lane.ID); err != nil {
		t.Fatal(err)
	}
	piSays(a, "working")
	piSays(b, "working")
	tick()
	a, b = reload(t, st, a), reload(t, st, b)
	if a.State != "working" || BoardColumn(a) != store.LaneColumn(lane.ID) || BoardColumn(b) != "working" {
		t.Fatalf("a card moved into a column of your own stays there while its pi works: %+v %+v", a, b)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order[store.LaneColumn(lane.ID)], []int64{a.ID}) || !equalIDs(order["working"], []int64{b.ID}) {
		t.Fatalf("a parked card is ordered in its own column only: %v", order)
	}
	piSays(a, "idle")
	tick()
	tick()
	if a = reload(t, st, a); a.State != "blocked" || a.AttentionAt == 0 || BoardColumn(a) != store.LaneColumn(lane.ID) {
		t.Fatalf("a parked card keeps its state and its ring: %+v", a)
	}
	if err := svc.SetLane(j, a, 0); err != nil {
		t.Fatal(err)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["blocked"], []int64{a.ID}) || len(order[store.LaneColumn(lane.ID)]) != 0 {
		t.Fatalf("out of the column, a card is last in the one its state names: %v", order)
	}

	c := startThread(t, svc, j, "C", "")
	e := startThread(t, svc, j, "E", "")
	if err := svc.Reorder(j, "draft", []int64{e.ID, x.ID, c.ID, 999, a.ID}); err != nil {
		t.Fatal(err)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["draft"], []int64{e.ID, c.ID}) || !equalIDs(order["blocked"], []int64{a.ID}) {
		t.Fatalf("a column's order takes the cards the column shows: %v", order)
	}
	if order, _ := st.CardOrder(other.ID); !equalIDs(order["draft"], []int64{x.ID, y.ID}) {
		t.Fatalf("reordering a column in one project leaves the same column in another alone: %v", order)
	}
	for _, column := range []string{"nope", store.LaneColumn(foreign.ID), "lane:999"} {
		if err := svc.Reorder(j, column, []int64{c.ID}); !IsRefusal(err) {
			t.Fatalf("reorder %q: %v", column, err)
		}
	}

	if err := svc.SetThreadColor(c, "mauve"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("an unknown colour: %v", err)
	}
	if err := svc.SetThreadColor(c, "red"); err != nil || reload(t, st, c).Color != "red" {
		t.Fatalf("a card's own colour: %v", err)
	}
	if err := svc.SetThreadColor(c, ""); err != nil || reload(t, st, c).Color != "" {
		t.Fatalf("cleared, the card wears its project's: %v", err)
	}

	if err := svc.SetLane(j, c, lane.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DoneThread(j, reload(t, st, c)); err != nil {
		t.Fatal(err)
	}
	if c = reload(t, st, c); c.LaneID != 0 || BoardColumn(c) != "done" {
		t.Fatalf("done takes a card out of a column of your own: %+v", c)
	}
	if err := svc.SetLane(j, e, lane.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenameLane(j, foreign.ID, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("renaming another project's column: %v", err)
	}
	if err := svc.DeleteLane(other, lane.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("removing another project's column: %v", err)
	}
	if err := svc.DeleteLane(j, lane.ID); err != nil {
		t.Fatal(err)
	}
	if e = reload(t, st, e); e.LaneID != 0 {
		t.Fatalf("a removed column frees its cards: %+v", e)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["draft"], []int64{e.ID}) {
		t.Fatalf("they go back to the end of the column their state names: %v", order)
	}
}

func TestForkThread(t *testing.T) {
	svc, st, work := threadsFixture(t)
	j, _ := svc.CreateProject("Multi", work, "sonnet", nil)
	a, b := startThread(t, svc, j, "A", "opus"), startThread(t, svc, j, "B", "")
	os.WriteFile(a.PiSession, []byte(threadHeader+threadUser+threadAnswer), 0o644)
	for _, th := range []*store.Thread{a, b} {
		st.UpdateThreadFields(th.ID, map[string]any{"state": "blocked", "color": "red"})
		st.AppendCard(j.ID, "blocked", th.ID)
	}
	a = reload(t, st, a)

	fork, err := svc.ForkThread(j, a, "")
	if err != nil {
		t.Fatal(err)
	}
	if fork.Name != "thread 3" || fork.JobID != j.ID || fork.OpenedFrom != a.ID || fork.State != "blocked" || fork.Model != "opus" || fork.Color != "red" || fork.AttentionAt != 0 {
		t.Fatalf("a fork is its source's copy, waiting on you: %+v", fork)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["blocked"], []int64{a.ID, fork.ID, b.ID}) {
		t.Fatalf("a fork is a second card after its source: %v", order)
	}
	fdir := filepath.Dir(fork.PiSession)
	waitFor(t, "the fork's pi to start", func() bool { return readFile(filepath.Join(fdir, "argv")) != "" })
	if args := readFile(filepath.Join(fdir, "argv")); !strings.Contains(args, "--session\n"+fork.PiSession+"\n") || !strings.Contains(args, "--name\nMulti · thread 3\n") || !strings.Contains(args, "--model\nopus\n") {
		t.Fatalf("the fork's pi resumes the copied conversation, on its source's model:\n%s", args)
	}
	copied := readFile(fork.PiSession)
	if !strings.Contains(copied, `"parentSession":"`+a.PiSession+`"`) || !strings.Contains(copied, threadUser) || !strings.Contains(copied, threadAnswer) {
		t.Fatalf("the fork starts from a copy of the conversation:\n%s", copied)
	}
	entries, _ := pi.ReadEntries(fork.PiSession)
	note := entries[len(entries)-1]
	if note.Kind != "custom_message" || note.CustomType != "driver-fork" || note.ParentID != "a1" ||
		!strings.Contains(note.Text, `"thread 3"`) || !strings.Contains(note.Text, `copy of thread "A"`) || !strings.Contains(note.Text, "subagents") {
		t.Fatalf("its conversation ends with the note that the work above is the source's: %+v", note)
	}
	if readFile(a.PiSession) != threadHeader+threadUser+threadAnswer {
		t.Fatal("the source's conversation changed")
	}

	c := startThread(t, svc, j, "C", "")
	blank, err := svc.ForkThread(j, c, " C  two ")
	if err != nil || blank.Name != "C two" || blank.State != "ready" {
		t.Fatalf("an unbriefed thread's fork is a draft: %+v %v", blank, err)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["draft"], []int64{c.ID, blank.ID}) {
		t.Fatalf("after its source in DRAFT: %v", order)
	}

	lane, _ := svc.AddLane(j, "Later")
	svc.SetLane(j, a, lane.ID)
	parked, err := svc.ForkThread(j, reload(t, st, a), "parked")
	if err != nil || parked.LaneID != lane.ID {
		t.Fatalf("a parked card's fork is parked with it: %+v %v", parked, err)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order[store.LaneColumn(lane.ID)], []int64{a.ID, parked.ID}) {
		t.Fatalf("after its source in the column: %v", order)
	}

	if err := svc.DoneThread(j, b); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(b.PiSession, []byte(threadHeader+threadUser+threadAnswer), 0o644)
	again, err := svc.ForkThread(j, reload(t, st, b), "again")
	if err != nil || again.State != "blocked" || !Live(again) {
		t.Fatalf("a done thread's fork is a thread with a pi of its own: %+v %v", again, err)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["blocked"], []int64{fork.ID, again.ID}) {
		t.Fatalf("last in BLOCKED, away from its source in DONE: %v", order)
	}

	before, _ := st.ListThreads(j.ID)
	if _, err := svc.ForkThread(j, a, strings.Repeat("x", MaxThreadNameLen+1)); !errors.Is(err, ErrBadInput) {
		t.Fatalf("a long name: %v", err)
	}
	gone := *j
	gone.Dir = filepath.Join(work, "gone")
	if _, err := svc.ForkThread(&gone, a, "nowhere"); !IsRefusal(err) {
		t.Fatalf("a project whose folder is gone: %v", err)
	}
	noPi := &Service{Store: st, Cfg: Config{Home: svc.Cfg.Home, PiBin: filepath.Join(work, "no-such-pi")}, Tmux: svc.Tmux}
	if _, err := noPi.ForkThread(j, a, "no pi"); !IsRefusal(err) {
		t.Fatalf("no pi: %v", err)
	}
	if after, _ := st.ListThreads(j.ID); len(after) != len(before) {
		t.Fatalf("a refused fork leaves nothing behind: %d → %d", len(before), len(after))
	}
}
