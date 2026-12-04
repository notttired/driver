package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"driver/internal/pi"
	"driver/internal/store"
)

func TestObserveThread(t *testing.T) {
	now := int64(1000)
	if got := ObserveThread("blocked", now-10, true, nil, now); got.State != "blocked" || got.Pi.State != "starting" {
		t.Fatalf("a thread opened on a blocked job keeps the job's column while pi boots: %+v", got)
	}
	if got := ObserveThread("working", now-10, true, nil, now); got.State != "working" || got.Pi.State != "starting" {
		t.Fatalf("on a working job: %+v", got)
	}
	if got := ObserveThread("working", now-500, true, nil, now); got.State != "blocked" || got.Pi.Reason != "silent" {
		t.Fatalf("no word after the grace: %+v", got)
	}
	if got := ObserveThread("working", now-10, false, nil, now); got.State != "blocked" || got.Pi.Reason != "exited" {
		t.Fatalf("dead pane: %+v", got)
	}
	if got := ObserveThread("working", now-10, true, &pi.Status{State: "idle"}, now); got.State != "blocked" || got.Pi.Reason != "idle" {
		t.Fatalf("idle: %+v", got)
	}
}

func threadsFixture(t *testing.T) (*Service, *store.Store, string) {
	t.Helper()
	if !NewTmux().Available() {
		t.Skip("tmux not on PATH")
	}
	sock, err := os.MkdirTemp("", "drvtmux")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	t.Setenv("TMUX_TMPDIR", sock)
	t.Setenv("TMUX", "")
	t.Cleanup(func() { NewTmux().run("kill-server") })
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	home, work := t.TempDir(), t.TempDir()
	fakePi := filepath.Join(t.TempDir(), "pi")
	os.WriteFile(fakePi, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DRIVER_JOB_DIR/argv\"\ncat > \"$DRIVER_JOB_DIR/typed\"\n"), 0o755)
	return &Service{Store: st, Cfg: Config{Home: home, Port: 7781, PiBin: fakePi}, Tmux: NewTmux()}, st, work
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func readFile(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

const (
	threadHeader = `{"type":"session","version":3,"id":"h"}` + "\n"
	threadUser   = `{"type":"message","id":"u1","parentId":"h","message":{"role":"user","content":"Go."}}` + "\n"
	threadAnswer = `{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"Done."}],"stopReason":"stop"}}` + "\n"
)

const threadFailed = `{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"Connection error."}}` + "\n"

func tickOf(t *testing.T, svc *Service, d *Daemon) func() {
	return func() {
		t.Helper()
		svc.Tmux.Invalidate()
		if _, err := d.tick(); err != nil {
			t.Fatal(err)
		}
	}
}

func startThread(t *testing.T, svc *Service, j *store.Job, name, model string) *store.Thread {
	t.Helper()
	th, err := svc.NewThread(j, name, model)
	if err != nil {
		t.Fatalf("new thread %s: %v", name, err)
	}
	waitFor(t, name+"'s pi to start", func() bool { return readFile(filepath.Join(filepath.Dir(th.PiSession), "argv")) != "" })
	return th
}

func piSays(th *store.Thread, state string) {
	os.WriteFile(filepath.Join(filepath.Dir(th.PiSession), "status.json"), []byte(`{"state":"`+state+`"}`), 0o644)
}

func reload(t *testing.T, st *store.Store, th *store.Thread) *store.Thread {
	t.Helper()
	got, err := st.GetThread(th.ID)
	if err != nil {
		t.Fatalf("thread %d: %v", th.ID, err)
	}
	return got
}

func TestThreadLifecycle(t *testing.T) {
	svc, st, work := threadsFixture(t)
	d := NewDaemon(svc)
	tick := tickOf(t, svc, d)
	j, err := svc.CreateProject("Multi", work, "sonnet", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewThread(j, strings.Repeat("x", MaxThreadNameLen+1), ""); !errors.Is(err, ErrBadInput) {
		t.Fatalf("a thread's name fits a card: %v", err)
	}
	a := startThread(t, svc, j, " A  thread ", "")
	b := startThread(t, svc, j, "B", "opus")
	if a.Name != "A thread" || a.State != "ready" || a.JobID != j.ID || a.OpenedFrom != 0 || a.Tmux != ThreadSessionName(j, a) ||
		filepath.Dir(filepath.Dir(a.PiSession)) != svc.Cfg.FreshJobDir(j) || a.PiSession == b.PiSession || readFile(a.PiSession) != "" {
		t.Fatalf("a new thread is a blank conversation with a pi of its own, in a dir of its own under its project's: %+v", a)
	}
	if args := readFile(filepath.Join(filepath.Dir(a.PiSession), "argv")); !strings.Contains(args, "--name\nMulti · A thread\n") || !strings.Contains(args, "--model\nsonnet\n") {
		t.Fatalf("its pi runs under the project's and its own name, on the project's model:\n%s", args)
	}
	if args := readFile(filepath.Join(filepath.Dir(b.PiSession), "argv")); !strings.Contains(args, "--model\nopus\n") {
		t.Fatalf("a thread that names a model runs on it:\n%s", args)
	}
	tick()
	if a, b = reload(t, st, a), reload(t, st, b); DisplayState(a) != "draft" || DisplayState(b) != "draft" {
		t.Fatalf("an unbriefed thread stays a draft: %+v %+v", a, b)
	}

	piSays(a, "working")
	piSays(b, "working")
	tick()
	piSays(b, "idle")
	tick()
	if b = reload(t, st, b); b.State != "working" {
		t.Fatalf("a thread's stop is held for a tick: %+v", b)
	}
	tick()
	a, b = reload(t, st, a), reload(t, st, b)
	if a.State != "working" || a.AttentionAt != 0 || b.State != "blocked" || b.AttentionAt == 0 {
		t.Fatalf("two threads of one project in different columns at once: %+v %+v", a, b)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["working"], []int64{a.ID}) || !equalIDs(order["blocked"], []int64{b.ID}) {
		t.Fatalf("each card is last in the column it arrived in: %v", order)
	}

	if err := svc.ReactivateThread(j, b); !IsRefusal(err) {
		t.Fatalf("a thread that is not done has nothing to reactivate: %v", err)
	}
	if err := svc.DoneThread(j, b); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "B's session to go", func() bool { svc.Tmux.Invalidate(); return !svc.Tmux.HasSession(b.Tmux) })
	if b = reload(t, st, b); b.State != "done" || b.Outcome != "accepted" || b.FinishedAt == 0 || b.AttentionAt != 0 {
		t.Fatalf("done: %+v", b)
	}
	tick()
	if a = reload(t, st, a); a.State != "working" || svc.Tmux.PaneDead(a.Tmux) {
		t.Fatalf("done on one thread leaves the project's other threads running: %+v", a)
	}
	if err := svc.DoneThread(j, b); !IsRefusal(err) {
		t.Fatalf("done twice: %v", err)
	}

	os.WriteFile(b.PiSession, []byte(threadHeader+threadUser+threadAnswer), 0o644)
	os.Remove(filepath.Join(filepath.Dir(b.PiSession), "argv"))
	if err := svc.ReactivateThread(j, b); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "B's pi to come back", func() bool { return readFile(filepath.Join(filepath.Dir(b.PiSession), "argv")) != "" })
	if args := readFile(filepath.Join(filepath.Dir(b.PiSession), "argv")); !strings.Contains(args, "--session\n"+b.PiSession+"\n") || strings.Contains(args, "continue") {
		t.Fatalf("a done thread reactivates on its own conversation, at its prompt:\n%s", args)
	}
	if b = reload(t, st, b); b.State != "working" || b.FinishedAt != 0 || b.Outcome != "" {
		t.Fatalf("reactivated: %+v", b)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["working"], []int64{a.ID, b.ID}) {
		t.Fatalf("a reactivated thread arrives last in WORKING: %v", order)
	}

	os.WriteFile(a.PiSession, []byte(threadHeader+threadUser), 0o644)
	if err := svc.KillThread(j, a); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "A's session to go", func() bool { svc.Tmux.Invalidate(); return !svc.Tmux.HasSession(a.Tmux) })
	if a = reload(t, st, a); a.State != "" || DisplayState(a) != "draft" || Live(a) {
		t.Fatalf("cancel puts the thread back to not started: %+v", a)
	}
	if err := svc.KillThread(j, a); !IsRefusal(err) {
		t.Fatalf("cancel twice: %v", err)
	}
	tick()
	if a = reload(t, st, a); a.State != "" {
		t.Fatalf("the tick leaves a thread that is not started alone: %+v", a)
	}
	os.Remove(filepath.Join(filepath.Dir(a.PiSession), "argv"))
	if err := svc.StartThread(j, a); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "A's pi to start again", func() bool { return readFile(filepath.Join(filepath.Dir(a.PiSession), "argv")) != "" })
	kept, _ := filepath.Glob(filepath.Join(filepath.Dir(a.PiSession), "session-*.jsonl"))
	if a = reload(t, st, a); a.State != "ready" || len(kept) != 1 || readFile(a.PiSession) != "" {
		t.Fatalf("a fresh start is a fresh conversation; the old one is kept under a dated name: %+v %v", a, kept)
	}
	if err := svc.StartThread(j, a); !IsRefusal(err) {
		t.Fatalf("starting a thread that is open: %v", err)
	}
	if err := svc.DoneThread(j, a); err != nil {
		t.Fatalf("an unbriefed thread can be finished: %v", err)
	}
	c := startThread(t, svc, j, "  ", "")
	if c.Name != "thread 3" {
		t.Fatalf("a thread opened without a name is numbered after every thread the project has had: %+v", c)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["draft"], []int64{c.ID}) {
		t.Fatalf("a new thread is last in DRAFT: %v", order)
	}
	if err := svc.SetThreadModel(c, "opus"); !IsRefusal(err) {
		t.Fatalf("an open thread's model is its pi's: %v", err)
	}
	if err := svc.KillThread(j, c); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetThreadModel(reload(t, st, c), " opus "); err != nil || reload(t, st, c).Model != "opus" {
		t.Fatalf("a thread that is not started can change its model: %v", err)
	}
	if err := svc.RenameThread(j, c, " "); !IsRefusal(err) {
		t.Fatalf("a thread is not renamed to nothing: %v", err)
	}
	if err := svc.RenameThread(j, c, " Side  quest "); err != nil || reload(t, st, c).Name != "Side quest" {
		t.Fatalf("rename: %v", err)
	}
}

func TestThreadOpensUnderTheTick(t *testing.T) {
	svc, st, work := threadsFixture(t)
	d := NewDaemon(svc)
	j, _ := svc.CreateProject("Multi", work, "", nil)
	other, _ := svc.CreateProject("Other", work, "", nil)
	first := startThread(t, svc, j, "first", "")
	os.WriteFile(first.PiSession, []byte(threadHeader+threadUser+threadAnswer), 0o644)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				svc.Tmux.Invalidate()
				d.tick()
			}
		}
	}()
	var made []*store.Thread
	for i := 0; i < 6; i++ {
		th, err := svc.NewThread(j, "", "")
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, th)
	}
	fork, err := svc.ForkThread(j, first, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.CloseProject(j); err != nil {
		t.Fatal(err)
	}
	j, _ = svc.Lookup("multi")
	if err := svc.ReopenProject(j); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	close(stop)
	<-stopped
	for _, th := range append(made, first) {
		if got := reload(t, st, th); got.State != "ready" || got.AttentionAt != 0 {
			t.Fatalf("a thread is a draft with no ring from the moment it opens, through its project closing and reopening, whatever the tick saw meanwhile: %+v", got)
		}
	}
	if got := reload(t, st, fork); got.State != "blocked" || got.AttentionAt != 0 {
		t.Fatalf("a fork waits on you with no ring: %+v", got)
	}
	if open, _ := svc.Projects(); slugsOf(open) != "multi other" || other.Closed() {
		t.Fatalf("projects: %s", slugsOf(open))
	}
}

func TestThreadRings(t *testing.T) {
	svc, st, work := threadsFixture(t)
	d := NewDaemon(svc)
	tick := tickOf(t, svc, d)
	j, _ := svc.CreateProject("Multi", work, "", nil)
	a, b := startThread(t, svc, j, "A", ""), startThread(t, svc, j, "B", "")
	piSays(a, "working")
	piSays(b, "working")
	tick()
	tick()
	rings := func() (int64, int64) {
		t.Helper()
		return reload(t, st, a).AttentionAt, reload(t, st, b).AttentionAt
	}
	if ra, rb := rings(); ra != 0 || rb != 0 {
		t.Fatalf("both working: no rings: %d %d", ra, rb)
	}
	piSays(b, "idle")
	tick()
	tick()
	if ra, rb := rings(); ra != 0 || rb == 0 {
		t.Fatalf("a thread that stops on its own rings its card: %d %d", ra, rb)
	}
	piSays(b, "working")
	tick()
	if _, rb := rings(); rb != 0 {
		t.Fatalf("working again: the ring goes: %d", rb)
	}
	piSays(a, "aborted")
	tick()
	tick()
	if ra, _ := rings(); ra != 0 || reload(t, st, a).State != "blocked" {
		t.Fatalf("a thread you stopped gets no ring: %d", ra)
	}
	piSays(b, "idle")
	tick()
	tick()
	b = reload(t, st, b)
	stamp := b.UpdatedAt
	st.UpdateThreadFields(b.ID, map[string]any{"updated_at": stamp - 100})
	if err := svc.MarkSeen(j, reload(t, st, b)); err != nil {
		t.Fatal(err)
	}
	if b = reload(t, st, b); b.AttentionAt != 0 || b.UpdatedAt != stamp-100 {
		t.Fatalf("looking at a card takes its ring off and leaves its age: %+v", b)
	}
}

func TestNoticesPerThread(t *testing.T) {
	svc, st, work := threadsFixture(t)
	svc.Cfg.Notify = true
	d := NewDaemon(svc)
	var banners []Notice
	d.Banner = func(n Notice) { banners = append(banners, n) }
	tick := tickOf(t, svc, d)
	j, _ := svc.CreateProject("Multi", work, "", nil)
	first, ci := startThread(t, svc, j, "Multi", ""), startThread(t, svc, j, "CI", "")
	piSays(first, "working")
	piSays(ci, "working")
	tick()
	tick()
	if len(banners) != 0 {
		t.Fatalf("both working: %+v", banners)
	}
	piSays(first, "idle")
	tick()
	tick()
	if len(banners) != 1 || banners[0] != (Notice{Slug: "multi", Thread: first.ID, Title: "Multi", Body: "idle"}) {
		t.Fatalf("a thread that stops is told once, under its project's name when it goes by it: %+v", banners)
	}
	piSays(ci, "idle")
	tick()
	tick()
	tick()
	if len(banners) != 2 || banners[1] != (Notice{Slug: "multi", Thread: ci.ID, Title: "Multi · CI", Body: "idle"}) {
		t.Fatalf("each thread is told once, as itself: %+v", banners)
	}
	piSays(ci, "working")
	tick()
	piSays(ci, "aborted")
	tick()
	tick()
	tick()
	if len(banners) != 2 {
		t.Fatalf("a thread you stopped yourself is not news: %+v", banners)
	}
	piSays(ci, "working")
	tick()
	piSays(ci, "idle")
	tick()
	tick()
	if len(banners) != 3 {
		t.Fatalf("the thread stops again: %+v", banners)
	}
	svc.Tmux.run("send-keys", "-t", "="+ci.Tmux+":", "C-d")
	waitFor(t, "the thread's pi to exit", func() bool { return svc.Tmux.PaneDead(ci.Tmux) })
	tick()
	tick()
	if len(banners) != 4 || banners[3] != (Notice{Slug: "multi", Thread: ci.ID, Title: "Multi · CI", Body: "exited"}) {
		t.Fatalf("a waiting thread whose pi then exits is told once more: %+v", banners)
	}
	tick()
	if len(banners) != 4 {
		t.Fatalf("and only once: %+v", banners)
	}

	late := NewDaemon(svc)
	late.Banner = func(n Notice) { banners = append(banners, n) }
	piSays(first, "working")
	st.UpdateThreadFields(first.ID, map[string]any{"state": "working"})
	piSays(first, "idle")
	lateTick := tickOf(t, svc, late)
	lateTick()
	lateTick()
	if got := reload(t, st, first); got.State != "blocked" || got.AttentionAt == 0 || len(banners) != 4 {
		t.Fatalf("a thread that stopped while driver was down rings its card but is not announced: %+v %+v", got, banners)
	}
}

func TestNoticesGoToTheApp(t *testing.T) {
	svc, _, _ := threadsFixture(t)
	svc.Cfg.Notify = true
	d := NewDaemon(svc)
	var banners []Notice
	d.Banner = func(n Notice) { banners = append(banners, n) }
	one := Notice{Slug: "multi", Thread: 7, Title: "Multi · CI", Body: "idle"}

	d.Notify(one)
	if len(banners) != 1 {
		t.Fatalf("nobody listening: the banner is the daemon's own: %+v", banners)
	}

	got := make(chan []Notice, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { got <- d.Listen(ctx) }()
	waitFor(t, "the app to listen", func() bool { return d.Listening() })
	d.Notify(one)
	select {
	case heard := <-got:
		if len(heard) != 1 || heard[0] != one {
			t.Fatalf("the app hears the notice: %+v", heard)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the app heard nothing")
	}
	if len(banners) != 1 {
		t.Fatalf("a notice the app took is not posted twice: %+v", banners)
	}

	waitFor(t, "the app to have left", func() bool { return !d.Listening() })
	idle := make(chan []Notice, 1)
	quiet, stop := context.WithCancel(context.Background())
	go func() { idle <- d.Listen(quiet) }()
	waitFor(t, "the app to listen again", func() bool { return d.Listening() })
	stop()
	if heard := <-idle; len(heard) != 0 {
		t.Fatalf("a wait that ends with no news: %+v", heard)
	}

	svc.Cfg.Notify = false
	d.Notify(one)
	if len(banners) != 1 {
		t.Fatalf("DRIVER_NOTIFY=off: %+v", banners)
	}
}

func TestArchiveStale(t *testing.T) {
	svc, st, work := threadsFixture(t)
	j, _ := svc.CreateProject("Multi", work, "", nil)
	now := time.Now().Unix()
	lane, err := st.AddLaneTo(j.ID, "later")
	if err != nil {
		t.Fatal(err)
	}
	put := func(name, state string, age int64, laneID int64) *store.Thread {
		t.Helper()
		th := &store.Thread{JobID: j.ID, Name: name, State: state, LaneID: laneID, UpdatedAt: now - age}
		if _, err := st.CreateThread(th); err != nil {
			t.Fatal(err)
		}
		return th
	}
	old := put("old", "done", 25*3600, 0)
	fresh := put("fresh", "done", 3600, 0)
	parked := put("parked", "done", 25*3600, lane.ID)
	busy := put("busy", "working", 25*3600, 0)
	live := put("live", "done", 25*3600, 0)
	sess := freshThreadSession(j, live)
	if err := svc.Tmux.NewSession(sess, work, "w", j.Slug, "sleep 60"); err != nil {
		t.Fatal(err)
	}
	st.UpdateThreadFields(live.ID, map[string]any{"tmux": sess, "updated_at": now - 25*3600})

	archived, err := svc.ArchiveStale(now)
	if err != nil || len(archived) != 1 || archived[0] != "multi · old" {
		t.Fatalf("a thread done for a day is archived: %v %v", archived, err)
	}
	for _, th := range []*store.Thread{fresh, parked, busy, live} {
		if reload(t, st, th).Archived() {
			t.Fatalf("%s is left on the board (done within the day, parked in a column of your own, not done, or with a live session)", th.Name)
		}
	}
	old = reload(t, st, old)
	if err := svc.ArchiveThread(j, busy); !IsRefusal(err) {
		t.Fatalf("only a done thread is archived: %v", err)
	}
	if err := svc.DeleteThread(j, fresh); !IsRefusal(err) {
		t.Fatalf("only an archived thread is deleted: %v", err)
	}
	if err := svc.ReactivateThread(j, old); !IsRefusal(err) {
		t.Fatalf("an archived thread is unarchived first: %v", err)
	}
	if err := svc.UnarchiveThread(j, old); err != nil {
		t.Fatal(err)
	}
	if old = reload(t, st, old); old.Archived() || old.State != "done" || now-old.UpdatedAt > 5 {
		t.Fatalf("unarchived: back in DONE, with another day: %+v", old)
	}
	if got, _ := svc.ArchiveStale(now); len(got) != 0 {
		t.Fatalf("an unarchived thread gets a fresh day: %v", got)
	}

	root := svc.Cfg.FreshJobDir(j)
	own := filepath.Join(root, fmt.Sprintf("t%d", old.ID))
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(own, "session.jsonl"), []byte(threadHeader), 0o644)
	st.UpdateThreadFields(old.ID, map[string]any{"pi_session": filepath.Join(own, "session.jsonl")})
	os.WriteFile(filepath.Join(root, "session.jsonl"), []byte(threadHeader), 0o644)
	st.UpdateThreadFields(fresh.ID, map[string]any{"pi_session": filepath.Join(root, "session.jsonl")})
	for _, th := range []*store.Thread{old, fresh} {
		if err := svc.ArchiveThread(j, reload(t, st, th)); err != nil {
			t.Fatal(err)
		}
		if err := svc.DeleteThread(j, reload(t, st, th)); err != nil {
			t.Fatal(err)
		}
		if _, err := st.GetThread(th.ID); err == nil {
			t.Fatalf("%s is deleted for good", th.Name)
		}
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Fatalf("a deleted thread's own dir goes: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "t"+fmt.Sprint(parked.ID))); err == nil {
		t.Fatal("unexpected dir")
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("a thread that lived in the project's own dir leaves that dir, and the threads under it, in place: %v", err)
	}
}

func TestRetryThread(t *testing.T) {
	svc, st, work := threadsFixture(t)
	j, _ := svc.CreateProject("flaky", work, "", nil)
	th := startThread(t, svc, j, "flaky", "")
	dir := filepath.Dir(th.PiSession)
	read := func(name string) string { return readFile(filepath.Join(dir, name)) }
	block := func() {
		t.Helper()
		st.UpdateThreadFields(th.ID, map[string]any{"state": "blocked", "attention_at": int64(77)})
		th = reload(t, st, th)
	}
	exitPi := func() {
		t.Helper()
		svc.Tmux.run("send-keys", "-t", "="+th.Tmux+":", "C-d")
		waitFor(t, "pi to exit", func() bool { return svc.Tmux.PaneDead(th.Tmux) })
	}

	block()
	piSays(th, "idle")
	os.WriteFile(th.PiSession, []byte(threadHeader+threadUser+threadAnswer), 0o644)
	if err := svc.RetryThread(j, th); !IsRefusal(err) {
		t.Fatalf("pi answered and waits on you: %v", err)
	}

	os.WriteFile(th.PiSession, []byte(threadHeader+threadUser+threadFailed), 0o644)
	if err := svc.RetryThread(j, th); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "continue typed into the pane", func() bool { return read("typed") == "continue\n" })
	if got := reload(t, st, th); got.State != "blocked" || got.AttentionAt != 77 {
		t.Fatalf("typing continue writes nothing; the tick moves the card: %+v", got)
	}

	exitPi()
	os.Remove(filepath.Join(dir, "argv"))
	if err := svc.RetryThread(j, th); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "pi to start again", func() bool { return read("argv") != "" })
	if args := read("argv"); !strings.Contains(args, "--session\n"+th.PiSession+"\n") || !strings.HasSuffix(args, "--\ncontinue\n") {
		t.Fatalf("a failed turn resumes with continue:\n%s", args)
	}
	got := reload(t, st, th)
	if got.State != "working" || got.AttentionAt != 0 || got.PiSession != th.PiSession || svc.Tmux.PaneDead(got.Tmux) {
		t.Fatalf("a resumed thread is in WORKING at once: %+v", got)
	}
	if order, _ := st.CardOrder(j.ID); !equalIDs(order["working"], []int64{th.ID}) {
		t.Fatalf("a resumed thread arrives in WORKING: %v", order)
	}
	if _, err := os.Stat(filepath.Join(dir, "status.json")); !os.IsNotExist(err) {
		t.Fatalf("the dead pi's status.json must go: %v", err)
	}

	th = got
	exitPi()
	block()
	os.WriteFile(th.PiSession, []byte(threadHeader+threadUser+threadAnswer), 0o644)
	os.Remove(filepath.Join(dir, "argv"))
	if err := svc.RetryThread(j, th); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "pi to start again", func() bool { return read("argv") != "" })
	if args := read("argv"); strings.Contains(args, "continue") {
		t.Fatalf("a finished turn comes back without a prompt:\n%s", args)
	}
	if got := reload(t, st, th); got.State != "blocked" || got.AttentionAt != 77 || svc.Tmux.PaneDead(got.Tmux) {
		t.Fatalf("after restart: %+v", got)
	}
}

func TestRetryAtStart(t *testing.T) {
	svc, st, work := threadsFixture(t)
	j, _ := svc.CreateProject("Multi", work, "", nil)
	open := func(name, state, status, lastTurn string) *store.Thread {
		t.Helper()
		th := startThread(t, svc, j, name, "")
		os.WriteFile(th.PiSession, []byte(threadHeader+threadUser+lastTurn), 0o644)
		piSays(th, status)
		st.UpdateThreadFields(th.ID, map[string]any{"state": state})
		return reload(t, st, th)
	}
	argv := func(th *store.Thread) string { return readFile(filepath.Join(filepath.Dir(th.PiSession), "argv")) }

	midTurn := open("mid-turn", "working", "working", "")
	waiting := open("waiting", "blocked", "idle", threadAnswer)
	svc.Tmux.run("kill-server")
	os.Remove(filepath.Join(filepath.Dir(midTurn.PiSession), "argv"))
	os.Remove(filepath.Join(filepath.Dir(waiting.PiSession), "argv"))
	survivor := open("survivor", "blocked", "idle", threadAnswer)
	quitter := open("quitter", "blocked", "idle", threadAnswer)

	d := NewDaemon(svc)
	tick := tickOf(t, svc, d)
	tick()
	svc.Tmux.run("send-keys", "-t", "="+quitter.Tmux+":", "C-d")
	waitFor(t, "the quitter's pi to exit", func() bool { return svc.Tmux.PaneDead(quitter.Tmux) })
	os.Remove(filepath.Join(filepath.Dir(quitter.PiSession), "argv"))
	tick()
	tick()

	waitFor(t, "the mid-turn thread's pi to come back", func() bool { return argv(midTurn) != "" })
	if args := argv(midTurn); !strings.Contains(args, "--session\n"+midTurn.PiSession+"\n") || !strings.HasSuffix(args, "--\ncontinue\n") {
		t.Fatalf("a turn cut off by the shutdown resumes with continue:\n%s", args)
	}
	if got := reload(t, st, midTurn); got.State != "working" || svc.Tmux.PaneDead(got.Tmux) {
		t.Fatalf("mid-turn after start: %+v", got)
	}
	waitFor(t, "the waiting thread's pi to come back", func() bool { return argv(waiting) != "" })
	if args := argv(waiting); !strings.Contains(args, "--session\n"+waiting.PiSession+"\n") || strings.Contains(args, "continue") {
		t.Fatalf("a thread that waited on you comes back at its prompt:\n%s", args)
	}
	if got := reload(t, st, waiting); got.State != "blocked" || svc.Tmux.PaneDead(got.Tmux) {
		t.Fatalf("waiting after start: %+v", got)
	}
	if got := reload(t, st, survivor); got.Tmux != survivor.Tmux || got.StartedAt != survivor.StartedAt || svc.Tmux.PaneDead(got.Tmux) {
		t.Fatalf("a thread whose pi was up is left alone: %+v", got)
	}
	if got := reload(t, st, quitter); got.State != "blocked" || !svc.Tmux.PaneDead(got.Tmux) || argv(quitter) != "" {
		t.Fatalf("a pi that exits once driver is up stays exited: %+v", got)
	}
}
