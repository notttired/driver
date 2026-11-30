package jobs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"driver/internal/pi"
	"driver/internal/store"
)

func TestDisplayStateAndObserve(t *testing.T) {
	now := int64(1_000_000)
	cases := []struct {
		name            string
		j               store.Job
		live            bool
		st              *pi.Status
		wantState, want string // derived state, pi state
		reason          string
	}{
		{"draft", store.Job{State: ""}, false, nil, "draft", "", ""},
		{"done", store.Job{State: "done"}, true, &pi.Status{State: "working"}, "done", "", ""},
		{"exited", store.Job{State: "working", StartedAt: now - 10}, false, &pi.Status{State: "working"}, "blocked", "exited", "exited"},
		{"working", store.Job{State: "blocked"}, true, &pi.Status{State: "working", Tool: "bash"}, "working", "working", ""},
		{"idle", store.Job{State: "working"}, true, &pi.Status{State: "idle"}, "blocked", "idle", "idle"},
		{"dialog", store.Job{State: "working"}, true, &pi.Status{State: "dialog"}, "blocked", "dialog", "dialog"},
		{"aborted", store.Job{State: "working"}, true, &pi.Status{State: "aborted"}, "blocked", "aborted", "aborted"},
		{"starting", store.Job{State: "working", StartedAt: now - 30}, true, nil, "working", "starting", ""},
		{"silent", store.Job{State: "working", StartedAt: now - 200}, true, nil, "blocked", "silent", "silent"},
		// a blocked job's fork: its own pi is booting; the card stays in BLOCKED
		{"blocked starting", store.Job{State: "blocked", StartedAt: now - 3}, true, nil, "blocked", "starting", ""},
		// an opened draft: pi at its prompt, nothing sent — stays in DRAFT
		{"ready starting", store.Job{State: "ready", StartedAt: now - 3}, true, nil, "ready", "starting", ""},
		{"ready", store.Job{State: "ready", StartedAt: now - 300}, true, &pi.Status{State: "ready"}, "ready", "ready", ""},
		{"ready silent", store.Job{State: "ready", StartedAt: now - 300}, true, nil, "blocked", "silent", "silent"},
		{"ready exited", store.Job{State: "ready", StartedAt: now - 10}, false, nil, "blocked", "exited", "exited"},
		{"ready briefed", store.Job{State: "ready"}, true, &pi.Status{State: "working", Tool: "read"}, "working", "working", ""},
		{"ready dialog", store.Job{State: "ready"}, true, &pi.Status{State: "dialog"}, "blocked", "dialog", "dialog"},
		// pi reporting ready from a working job (a /new in the pane) is a draft again
		{"working to ready", store.Job{State: "working"}, true, &pi.Status{State: "ready"}, "ready", "ready", ""},
	}
	for _, c := range cases {
		o := Observe(&c.j, []Observation{ObserveThread(c.j.State, c.j.StartedAt, c.live, c.st, now)})
		if o.State != c.wantState {
			t.Errorf("%s: state %q want %q", c.name, o.State, c.wantState)
		}
		if c.want == "" {
			if o.Pi != nil {
				t.Errorf("%s: pi must be nil", c.name)
			}
			continue
		}
		if o.Pi == nil || o.Pi.State != c.want || o.Pi.Reason != c.reason {
			t.Errorf("%s: pi = %+v", c.name, o.Pi)
		}
	}
	if o := Observe(&store.Job{State: "working"}, nil); o.State != "blocked" || o.Pi.Reason != "exited" {
		t.Errorf("an open job with no tab: %+v", o)
	}
	if DisplayState(&store.Job{State: ""}) != "draft" || DisplayState(&store.Job{State: "weird"}) != "draft" || DisplayState(&store.Job{State: "blocked"}) != "blocked" || DisplayState(&store.Job{State: "ready"}) != "draft" {
		t.Error("DisplayState")
	}
	if Opened(&store.Job{State: ""}) || !Opened(&store.Job{State: "ready"}) || !Opened(&store.Job{State: "done"}) {
		t.Error("Opened")
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		prev, next, reason string
		enters             string
		attention          int
	}{
		{"working", "blocked", "idle", "blocked", 1},
		{"working", "blocked", "dialog", "blocked", 1},
		{"working", "blocked", "exited", "blocked", 1},
		{"working", "blocked", "silent", "blocked", 1},
		{"ready", "blocked", "exited", "blocked", 1},
		// an interrupt the operator sent: no ring
		{"working", "blocked", "aborted", "blocked", 0},
		{"blocked", "working", "", "working", -1},
		{"blocked", "ready", "", "draft", -1},
		{"ready", "working", "", "working", 0},
		{"working", "ready", "", "draft", 0},
		// a draft whose pi opened: still DRAFT, nothing to do
		{"", "ready", "", "", 0},
	}
	for _, c := range cases {
		got := classify(c.prev, c.next, c.reason)
		if got.enters != c.enters || got.attention != c.attention {
			t.Errorf("classify(%q, %q, %q) = %+v, want enters %q attention %d", c.prev, c.next, c.reason, got, c.enters, c.attention)
		}
	}
}

func TestHoldBlocked(t *testing.T) {
	// first blocked reading of a working job is held
	state, first := holdBlocked("working", "blocked", 0, 5)
	if state != "working" || first != 5 {
		t.Fatalf("first reading: %s %d", state, first)
	}
	// adjacent second reading confirms
	state, first = holdBlocked("working", "blocked", 5, 6)
	if state != "blocked" || first != 5 {
		t.Fatalf("second reading: %s %d", state, first)
	}
	// a non-adjacent stale hold restarts
	state, first = holdBlocked("working", "blocked", 5, 9)
	if state != "working" || first != 9 {
		t.Fatalf("stale hold: %s %d", state, first)
	}
	// working readings clear the hold; blocked → working is immediate
	if s, f := holdBlocked("working", "working", 5, 6); s != "working" || f != 0 {
		t.Fatal("working clears")
	}
	if s, f := holdBlocked("blocked", "working", 0, 6); s != "working" || f != 0 {
		t.Fatal("unblock immediate")
	}
	if s, _ := holdBlocked("blocked", "blocked", 0, 6); s != "blocked" {
		t.Fatal("blocked stays")
	}
}

func TestLaunchCommand(t *testing.T) {
	cfg := Config{Home: "/h o/me", Port: 7781, PiFlags: []string{"-a", "--x"}}
	j := &store.Job{ID: 7, Slug: "my-job", Name: "My Job", Model: "it's"}
	tab := &store.Thread{ID: 3, Name: "My Job"}
	cmd := cfg.ThreadLaunchCommand(j, tab, "/opt/bin/pi", "/h o/me/jobs/my-job-7/t3/session.jsonl")
	want := `env DRIVER_JOB_DIR='/h o/me/jobs/my-job-7/t3' DRIVER_JOB_SLUG='my-job' DRIVER_SERVE='http://127.0.0.1:7781' '/opt/bin/pi' --session '/h o/me/jobs/my-job-7/t3/session.jsonl' --name 'My Job' --model 'it'\''s' -e '/h o/me/ext/driver.ts' '-a' '--x'`
	if cmd != want {
		t.Fatalf("\n got %s\nwant %s", cmd, want)
	}
	tab.Name = "CI"
	if cmd := cfg.ThreadLaunchCommand(j, tab, "pi", "/d/session.jsonl"); !strings.Contains(cmd, "--name 'My Job · CI'") {
		t.Fatalf("a tab with a name of its own: %s", cmd)
	}
	j.Model = ""
	j.Name = "" // no name recorded: pi's session is called after the slug
	tab.Name = "my-job"
	cfg.PiFlags = nil
	cmd = cfg.ThreadLaunchCommand(j, tab, "pi", "/d/session.jsonl")
	if strings.Contains(cmd, "--model") || !strings.Contains(cmd, "--name 'my-job'") || strings.Contains(cmd, " -- ") || !strings.HasSuffix(cmd, "-e '/h o/me/ext/driver.ts'") {
		t.Fatalf("bare cmd: %s", cmd)
	}
	if ShellQuote(`a'b`) != `'a'\''b'` {
		t.Fatal("ShellQuote")
	}
	cmd = cfg.ThreadLaunchCommand(j, tab, "pi", "/d/session.jsonl", "continue")
	if !strings.HasSuffix(cmd, "-e '/h o/me/ext/driver.ts' -- 'continue'") {
		t.Fatalf("cmd with a first prompt: %s", cmd)
	}
}

func TestPlanRetry(t *testing.T) {
	user := pi.Message{Role: "user", Text: "Go."}
	failed := pi.Conversation{Messages: []pi.Message{user, {Role: "assistant", End: "error", Error: "Connection error."}}}
	answered := pi.Conversation{Messages: []pi.Message{user, {Role: "assistant", Text: "Done."}}}
	interrupted := pi.Conversation{Messages: []pi.Message{user, {Role: "assistant", End: "aborted"}}}
	cutOff := pi.Conversation{Messages: []pi.Message{user}, Pending: true}
	idle, dialog, aborted := &pi.Status{State: "idle"}, &pi.Status{State: "dialog"}, &pi.Status{State: "aborted"}
	cases := []struct {
		name string
		live bool
		st   *pi.Status
		conv pi.Conversation
		want RetryPlan
	}{
		{"pi gave up on the network", true, idle, failed, RetryContinue},
		{"pi answered and waits on you", true, idle, answered, RetryNone},
		{"pi asks you something", true, dialog, failed, RetryNone},
		{"you stopped it", true, aborted, interrupted, RetryNone},
		{"no word from pi yet", true, nil, failed, RetryNone},
		{"pi exited after answering", false, nil, answered, RetryRestart},
		{"pi exited on a failed turn", false, idle, failed, RetryResume},
		{"pi exited mid-turn", false, nil, cutOff, RetryResume},
		{"pi exited after you stopped it", false, aborted, interrupted, RetryRestart},
		{"pi exited before anything was said", false, nil, pi.Conversation{}, RetryRestart},
	}
	for _, c := range cases {
		if got := planRetry(c.live, c.st, c.conv); got != c.want {
			t.Errorf("%s: %q want %q", c.name, got, c.want)
		}
	}
}

// TestRetry drives Retry against a tmux server of its own, with a stand-in
// for pi that records its arguments and what is typed into its pane.
func TestRetry(t *testing.T) {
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
	defer st.Close()
	home, work := t.TempDir(), t.TempDir()
	fakePi := filepath.Join(t.TempDir(), "pi")
	os.WriteFile(fakePi, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DRIVER_JOB_DIR/argv\"\ncat > \"$DRIVER_JOB_DIR/typed\"\n"), 0o755)
	svc := &Service{Store: st, Cfg: Config{Home: home, Port: 7781, PiBin: fakePi}, Tmux: NewTmux()}

	j, err := svc.Create("flaky", "", work, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Submit(j); err != nil {
		t.Fatal(err)
	}
	j, _ = st.GetJobBySlug("flaky")
	tab := firstTab(t, svc, j)
	sess, jobDir := ThreadSessionName(j, tab), filepath.Dir(tab.PiSession)
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(jobDir, name))
		return string(b)
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	waitFor("pi to start", func() bool { return read("argv") != "" })
	transcript := func(last string) {
		t.Helper()
		body := `{"type":"session","version":3,"id":"h"}` + "\n" +
			`{"type":"message","id":"u1","parentId":"h","message":{"role":"user","content":"Go."}}` + "\n" + last + "\n"
		if err := os.WriteFile(tab.PiSession, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	failedTurn := `{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"Connection error."}}`
	answeredTurn := `{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"Done."}],"stopReason":"stop"}}`
	block := func() {
		t.Helper()
		cur, _ := st.GetJobBySlug("flaky")
		if _, err := st.UpdateJobFields(cur.ID, cur.Rev, map[string]any{"state": "blocked", "attention_at": int64(77)}); err != nil {
			t.Fatal(err)
		}
		j, _ = st.GetJobBySlug("flaky")
	}
	exitPi := func() {
		t.Helper()
		svc.Tmux.run("send-keys", "-t", "="+sess+":", "C-d")
		waitFor("pi to exit", func() bool { return svc.Tmux.PaneDead(sess) })
	}

	if err := svc.Retry(j); !IsRefusal(err) {
		t.Fatalf("a job that is not blocked: %v", err)
	}

	block()
	os.WriteFile(filepath.Join(jobDir, "status.json"), []byte(`{"state":"idle"}`), 0o644)
	transcript(answeredTurn)
	if err := svc.Retry(j); !IsRefusal(err) {
		t.Fatalf("pi answered and waits on you: %v", err)
	}

	transcript(failedTurn)
	if err := svc.Retry(j); err != nil {
		t.Fatal(err)
	}
	waitFor("continue typed into the pane", func() bool { return read("typed") == "continue\n" })
	if got, _ := st.GetJobBySlug("flaky"); got.State != "blocked" || got.Rev != j.Rev {
		t.Fatalf("typing continue writes nothing; the tick moves the card: %+v", got)
	}

	exitPi()
	os.Remove(filepath.Join(jobDir, "argv"))
	if err := svc.Retry(j); err != nil {
		t.Fatal(err)
	}
	waitFor("pi to start again", func() bool { return read("argv") != "" })
	if args := read("argv"); !strings.Contains(args, "--session\n"+tab.PiSession+"\n") || !strings.HasSuffix(args, "--\ncontinue\n") {
		t.Fatalf("a failed turn resumes with continue:\n%s", args)
	}
	if got, _ := st.GetThread(tab.ID); got.Tmux != sess || got.PiSession != tab.PiSession || svc.Tmux.PaneDead(sess) {
		t.Fatalf("after resume: %+v", got)
	}
	if got, _ := st.GetJobBySlug("flaky"); got.State != "working" || got.AttentionAt != 0 {
		t.Fatalf("a resumed tab puts its job in WORKING at once: %+v", got)
	}
	if order, _ := st.GetBoardOrder(); !equalIDs(order["working"], []int64{j.ID}) {
		t.Fatalf("a resumed job arrives in WORKING: %v", order)
	}
	if _, err := os.Stat(filepath.Join(jobDir, "status.json")); !os.IsNotExist(err) {
		t.Fatalf("the dead pi's status.json must go: %v", err)
	}

	exitPi()
	block()
	transcript(answeredTurn)
	os.Remove(filepath.Join(jobDir, "argv"))
	if err := svc.Retry(j); err != nil {
		t.Fatal(err)
	}
	waitFor("pi to start again", func() bool { return read("argv") != "" })
	if args := read("argv"); strings.Contains(args, "continue") {
		t.Fatalf("a finished turn comes back without a prompt:\n%s", args)
	}
	if got, _ := st.GetJobBySlug("flaky"); got.State != "blocked" || got.AttentionAt != 77 || svc.Tmux.PaneDead(sess) {
		t.Fatalf("after restart: %+v", got)
	}
}

// TestRetryAtStart: the machine shut down under the jobs, driver starts at
// login and brings back every job whose pi was gone by then, as RETRY would.
func TestRetryAtStart(t *testing.T) {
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
	defer st.Close()
	home, work := t.TempDir(), t.TempDir()
	fakePi := filepath.Join(t.TempDir(), "pi")
	os.WriteFile(fakePi, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DRIVER_JOB_DIR/argv\"\ncat > \"$DRIVER_JOB_DIR/typed\"\n"), 0o755)
	svc := &Service{Store: st, Cfg: Config{Home: home, Port: 7781, PiBin: fakePi}, Tmux: NewTmux()}

	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	tabs := map[string]*store.Thread{}
	dir := func(j *store.Job) string { return filepath.Dir(tabs[j.Slug].PiSession) }
	sessOf := func(j *store.Job) string { return ThreadSessionName(j, tabs[j.Slug]) }
	read := func(j *store.Job, name string) string {
		b, _ := os.ReadFile(filepath.Join(dir(j), name))
		return string(b)
	}
	answered := `{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"Done."}],"stopReason":"stop"}}`
	open := func(slug, state, status, lastTurn string) *store.Job {
		t.Helper()
		j, err := svc.Create(slug, "", work, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.Submit(j); err != nil {
			t.Fatal(err)
		}
		j, _ = st.GetJobBySlug(slug)
		tabs[slug] = firstTab(t, svc, j)
		waitFor(slug+"'s pi to start", func() bool { return read(j, "argv") != "" })
		body := `{"type":"session","version":3,"id":"h"}` + "\n" +
			`{"type":"message","id":"u1","parentId":"h","message":{"role":"user","content":"Go."}}` + "\n" + lastTurn
		if err := os.WriteFile(tabs[slug].PiSession, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir(j), "status.json"), []byte(`{"state":"`+status+`"}`), 0o644)
		if _, err := st.UpdateJobFields(j.ID, j.Rev, map[string]any{"state": state}); err != nil {
			t.Fatal(err)
		}
		j, _ = st.GetJobBySlug(slug)
		return j
	}

	midTurn := open("mid-turn", "working", "working", "")
	waiting := open("waiting", "blocked", "idle", answered+"\n")
	svc.Tmux.run("kill-server")
	os.Remove(filepath.Join(dir(midTurn), "argv"))
	os.Remove(filepath.Join(dir(waiting), "argv"))
	survivor := open("survivor", "blocked", "idle", answered+"\n")
	quitter := open("quitter", "blocked", "idle", answered+"\n")

	d := NewDaemon(svc)
	tick := func() {
		t.Helper()
		svc.Tmux.Invalidate()
		if _, err := d.tick(); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	svc.Tmux.run("send-keys", "-t", "="+sessOf(quitter)+":", "C-d")
	waitFor("the quitter's pi to exit", func() bool { return svc.Tmux.PaneDead(sessOf(quitter)) })
	os.Remove(filepath.Join(dir(quitter), "argv"))
	tick()
	tick()

	waitFor("the mid-turn job's pi to come back", func() bool { return read(midTurn, "argv") != "" })
	if args := read(midTurn, "argv"); !strings.Contains(args, "--session\n"+tabs["mid-turn"].PiSession+"\n") || !strings.HasSuffix(args, "--\ncontinue\n") {
		t.Fatalf("a turn cut off by the shutdown resumes with continue:\n%s", args)
	}
	if got, _ := st.GetJobBySlug("mid-turn"); got.State != "working" || svc.Tmux.PaneDead(sessOf(got)) {
		t.Fatalf("mid-turn after start: %+v", got)
	}

	waitFor("the waiting job's pi to come back", func() bool { return read(waiting, "argv") != "" })
	if args := read(waiting, "argv"); !strings.Contains(args, "--session\n"+tabs["waiting"].PiSession+"\n") || strings.Contains(args, "continue") {
		t.Fatalf("a job that waited on you comes back at its prompt:\n%s", args)
	}
	if got, _ := st.GetJobBySlug("waiting"); got.State != "blocked" || svc.Tmux.PaneDead(sessOf(got)) {
		t.Fatalf("waiting after start: %+v", got)
	}

	if got, _ := st.GetThread(tabs["survivor"].ID); got.Tmux != tabs["survivor"].Tmux || got.StartedAt != tabs["survivor"].StartedAt || svc.Tmux.PaneDead(sessOf(survivor)) {
		t.Fatalf("a job whose pi was up is left alone: %+v", got)
	}

	if got, _ := st.GetJobBySlug("quitter"); got.State != "blocked" || !svc.Tmux.PaneDead(sessOf(got)) || read(quitter, "argv") != "" {
		t.Fatalf("a pi that exits once driver is up stays exited: %+v", got)
	}
}

func TestEditorArgv(t *testing.T) {
	cases := []struct{ editor, code, dir, want string }{
		{"", "/usr/local/bin/code", "/w d", "/usr/local/bin/code|/w d"},
		{"", "", "/w", "open|-b|com.microsoft.VSCode|/w"},
		{"cursor -r", "/usr/local/bin/code", "/w", "cursor|-r|/w"},
		{"  zed  ", "", "/w", "zed|/w"},
	}
	for _, c := range cases {
		if got := strings.Join(EditorArgv(c.editor, c.code, c.dir), "|"); got != c.want {
			t.Errorf("EditorArgv(%q, %q, %q) = %q, want %q", c.editor, c.code, c.dir, got, c.want)
		}
	}
}

func TestSlugColorKind(t *testing.T) {
	for _, ok := range []string{"a", "a-b", "0", strings.Repeat("a", 64)} {
		if !ValidSlug(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "-a", "A", "a_b", "a b", strings.Repeat("a", 65), "é"} {
		if ValidSlug(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
	if !ValidColor("cyan") || ValidColor("") || ValidColor("black") {
		t.Error("ValidColor")
	}
	if n, err := CleanName("  Fix  the\n-50  bug "); err != nil || n != "Fix the -50 bug" {
		t.Errorf("CleanName = %q, %v", n, err)
	}
	if n, err := CleanName(strings.Repeat("é", MaxNameLen)); err != nil || n == "" {
		t.Errorf("CleanName at the limit: %q, %v", n, err)
	}
	if _, err := CleanName(strings.Repeat("a", MaxNameLen+1)); !errors.Is(err, ErrBadInput) {
		t.Errorf("CleanName over the limit: %v", err)
	}
	if ValidLinkURL("ftp://x") || ValidLinkURL("github.com/x") || !ValidLinkURL("http://x/y") {
		t.Error("ValidLinkURL")
	}
}

func TestLinkURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/o/r/pull/12":                                             "https://github.com/o/r/pull/12",
		"https://github.com/o/r/pull/12/":                                            "https://github.com/o/r/pull/12",
		"https://github.com/o/r/pull/12#discussion_r4459890850":                      "https://github.com/o/r/pull/12",
		"https://github.com/o/r/pull/12#issuecomment-6614840101":                     "https://github.com/o/r/pull/12",
		"https://github.com/o/r/pull/12/files?w=1":                                   "https://github.com/o/r/pull/12",
		"https://github.com/o/r/pull/12/changes":                                     "https://github.com/o/r/pull/12",
		"https://github.com/o/r/pull/12/changes/c3710a3#diff-e999":                   "https://github.com/o/r/pull/12",
		"https://github.com/o/r/pull/12/commits/fdfd888":                             "https://github.com/o/r/pull/12",
		"https://delta.shopify.io/shop/world/pull/2345778#discussion_r2459726512142": "https://delta.shopify.io/shop/world/pull/2345778",
		"https://delta.shopify.io/shop/world/pull/2345551/files":                     "https://delta.shopify.io/shop/world/pull/2345551",
		"https://github.com/o/r/pulls?q=is%3Apr":                                     "https://github.com/o/r/pulls?q=is%3Apr",
		"https://github.com/o/r/blob/main/x.go#L10-L20":                              "https://github.com/o/r/blob/main/x.go",
		"https://buildkite.com/o/p/builds/25352#01a18d86":                            "https://buildkite.com/o/p/builds/25352",
		"https://pkgs.shopify.io/basic/gems/ruby/":                                   "https://pkgs.shopify.io/basic/gems/ruby",
		"https://example.com/":                                                       "https://example.com",
		"https://example.com/a/?q=1#top":                                             "https://example.com/a?q=1",
		"https://drawr.quick.shopify.io/b/O8V6?page=p1":                              "https://drawr.quick.shopify.io/b/O8V6?page=p1",
		"https://app.example.com/#/settings":                                         "https://app.example.com/#/settings",
		"https://app.example.com/#!/users":                                           "https://app.example.com/#!/users",
		" https://example.com/doc ":                                                  "https://example.com/doc",
	} {
		if got := LinkURL(raw); got != want {
			t.Errorf("LinkURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func tabOn(st *store.Store, j *store.Job, session string) *store.Thread {
	tab := &store.Thread{JobID: j.ID, Name: j.Slug, PiSession: session}
	st.CreateThread(tab)
	return tab
}

func TestCreateRename(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := &Service{Store: st, Cfg: Config{DefaultDir: t.TempDir()}, Tmux: NewTmux()}

	j, err := svc.Create("my-job", "  My   Job ", "", "")
	if err != nil || j.Slug != "my-job" || j.Name != "My Job" || j.DisplayName() != "My Job" {
		t.Fatalf("create: %v %+v", err, j)
	}
	if _, err := svc.Create("other", strings.Repeat("x", MaxNameLen+1), "", ""); !errors.Is(err, ErrBadInput) {
		t.Fatalf("long name: %v", err)
	}

	// the name alone: same slug, no session business
	if to, err := svc.Rename(j, "my-job", "Renamed"); err != nil || to != "my-job" {
		t.Fatalf("rename name only: %v %q", err, to)
	}
	j, _ = st.GetJobBySlug("my-job")
	if j.Name != "Renamed" {
		t.Fatalf("name after rename: %+v", j)
	}
	// nothing changes: nothing is written
	rev := j.Rev
	if to, err := svc.Rename(j, "my-job", "Renamed"); err != nil || to != "my-job" {
		t.Fatalf("no-op rename: %v %q", err, to)
	}
	if j, _ = st.GetJobBySlug("my-job"); j.Rev != rev {
		t.Fatalf("no-op rename bumped rev %d → %d", rev, j.Rev)
	}
	// slug and name together
	if to, err := svc.Rename(j, "new-job", "New Job"); err != nil || to != "new-job" {
		t.Fatalf("rename both: %v %q", err, to)
	}
	if _, err := st.GetJobBySlug("my-job"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old slug still there: %v", err)
	}
	j, _ = st.GetJobBySlug("new-job")
	if j.Name != "New Job" || j.DisplayName() != "New Job" {
		t.Fatalf("after rename both: %+v", j)
	}
	// clearing the name: the card goes by the slug again
	if _, err := svc.Rename(j, "new-job", ""); err != nil {
		t.Fatal(err)
	}
	j, _ = st.GetJobBySlug("new-job")
	if j.Name != "" || j.DisplayName() != "new-job" {
		t.Fatalf("cleared name: %+v", j)
	}
	if _, err := svc.Rename(j, "Bad Slug", "x"); err == nil {
		t.Fatal("invalid slug accepted")
	}
}

func TestFork(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	home, work := t.TempDir(), t.TempDir()
	svc := &Service{Store: st, Cfg: Config{Home: home, DefaultDir: work}, Tmux: NewTmux()}

	// a not-started draft carrying everything a draft can
	src := &store.Job{Slug: "orig", Name: "Original", Dir: work, Model: "sonnet", Color: "red", Spec: "the brief", Notes: "remember this"}
	if _, err := st.CreateJob(src); err != nil {
		t.Fatal(err)
	}
	aaa, _ := svc.Create("aaa", "", work, "")
	zzz, _ := svc.Create("zzz", "", work, "")
	if err := st.SetBoardColumn("draft", []int64{zzz.ID, src.ID, aaa.ID}); err != nil {
		t.Fatal(err)
	}

	fork, err := svc.Fork(src, "orig-fork", "Original fork")
	if err != nil {
		t.Fatal(err)
	}
	if fork.Slug != "orig-fork" || fork.Name != "Original fork" || fork.Dir != work || fork.Model != "sonnet" ||
		fork.Color != "red" || fork.Spec != "the brief" || fork.Notes != "remember this" ||
		fork.State != "" || fork.ID == src.ID {
		t.Fatalf("draft fork: %+v", fork)
	}
	if tabs, _ := st.ListThreads(fork.ID); len(tabs) != 0 {
		t.Fatalf("a draft's fork has no tabs: %+v", tabs)
	}
	order, _ := st.GetBoardOrder()
	if want := []int64{zzz.ID, src.ID, fork.ID, aaa.ID}; !equalIDs(order["draft"], want) {
		t.Fatalf("draft order %v want %v", order["draft"], want)
	}
	if _, err := os.Stat(svc.Cfg.FreshJobDir(fork)); !os.IsNotExist(err) {
		t.Errorf("a draft without a transcript needs no job dir: %v", err)
	}

	// a parked job's fork is parked beside it
	lane, err := svc.AddLane("later")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetLane(aaa, lane.ID); err != nil {
		t.Fatal(err)
	}
	aaa, _ = st.GetJobBySlug("aaa")
	laneFork, err := svc.Fork(aaa, "aaa-fork", "")
	if err != nil {
		t.Fatal(err)
	}
	if laneFork.LaneID != lane.ID {
		t.Fatalf("lane fork: %+v", laneFork)
	}
	order, _ = st.GetBoardOrder()
	if want := []int64{aaa.ID, laneFork.ID}; !equalIDs(order[store.LaneColumn(lane.ID)], want) {
		t.Fatalf("lane order %v want %v", order[store.LaneColumn(lane.ID)], want)
	}
	if want := []int64{zzz.ID, src.ID, fork.ID}; !equalIDs(order["draft"], want) {
		t.Fatalf("draft order after parking %v want %v", order["draft"], want)
	}

	// refusals leave nothing behind
	for _, c := range []struct{ to, name string }{{"orig", "x"}, {"orig-fork", "x"}, {"Bad Slug", "x"}} {
		if _, err := svc.Fork(src, c.to, c.name); !IsRefusal(err) {
			t.Errorf("fork to %q: %v", c.to, err)
		}
	}
	if _, err := svc.Fork(src, "long", strings.Repeat("x", MaxNameLen+1)); !errors.Is(err, ErrBadInput) {
		t.Errorf("long name: %v", err)
	}
	if all, _ := st.ListJobs(); len(all) != 5 {
		t.Fatalf("jobs after refusals: %d", len(all))
	}

	// a done job with a transcript: the fork is done too, on a copy of it
	done, _ := svc.Create("done-job", "Done Job", work, "")
	doneDir := svc.Cfg.FreshJobDir(done)
	if err := os.MkdirAll(doneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	transcript := `{"type":"session","version":3,"id":"0199f2a0-0000-7000-8000-000000000001","timestamp":"2026-10-01T10:00:00.000Z","cwd":"` + work + `"}` + "\n" +
		`{"type":"message","id":"a","parentId":null,"timestamp":"2026-10-01T10:00:02.000Z","message":{"role":"user","content":[{"type":"text","text":"hi https://example.com/from-chat"}]}}` + "\n" +
		`{"type":"message","id":"b","parentId":"a","timestamp":"2026-10-01T10:00:03.000Z","message":{"role":"assistant","content":[{"type":"text","text":"hello"}],"stopReason":"stop"}}` + "\n"
	sessionFile := filepath.Join(doneDir, "session.jsonl")
	if err := os.WriteFile(sessionFile, []byte(transcript), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(doneDir, "status.json"), []byte(`{"state":"idle"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateJobFields(done.ID, done.Rev, map[string]any{
		"state": "done", "outcome": "accepted", "started_at": int64(100), "finished_at": int64(200),
	}); err != nil {
		t.Fatal(err)
	}
	doneTab := &store.Thread{JobID: done.ID, Name: "Done Job", PiSession: sessionFile, StartedAt: 100, ClosedAt: 200}
	st.CreateThread(doneTab)
	if err := svc.setDoneTabs(done, []int64{doneTab.ID}); err != nil {
		t.Fatal(err)
	}
	done, _ = st.GetJobBySlug("done-job")
	f2, err := svc.Fork(done, "done-fork", "")
	if err != nil {
		t.Fatal(err)
	}
	f2Tabs, _ := st.ListThreads(f2.ID)
	if f2.State != "done" || f2.Outcome != "accepted" || f2.StartedAt != 100 || f2.FinishedAt != 200 ||
		f2.Name != "" || f2.DisplayName() != "done-fork" || len(f2Tabs) != 1 {
		t.Fatalf("done fork: %+v %+v", f2, f2Tabs)
	}
	f2Tab := f2Tabs[0]
	f2Dir := filepath.Dir(f2Tab.PiSession)
	if !f2Tab.Closed() || f2Tab.Name != "Done Job" || filepath.Dir(f2Dir) != svc.Cfg.FreshJobDir(f2) {
		t.Fatalf("the done fork's tab, closed, in its own dir: %+v", f2Tab)
	}
	copied, err := os.ReadFile(f2Tab.PiSession)
	if err != nil {
		t.Fatal(err)
	}
	gotLines, wantLines := strings.Split(strings.TrimSuffix(string(copied), "\n"), "\n"), strings.Split(strings.TrimSuffix(transcript, "\n"), "\n")
	if len(gotLines) != 3 || gotLines[0] == wantLines[0] || !strings.Contains(gotLines[0], `"parentSession":"`+sessionFile+`"`) ||
		gotLines[1] != wantLines[1] || gotLines[2] != wantLines[2] {
		t.Fatalf("copied transcript:\n%s", copied)
	}
	if _, err := os.Stat(filepath.Join(f2Dir, "status.json")); !os.IsNotExist(err) {
		t.Error("status.json must not be copied")
	}
	if back, _ := os.ReadFile(sessionFile); string(back) != transcript {
		t.Error("the original transcript changed")
	}
	order, _ = st.GetBoardOrder()
	if want := []int64{done.ID, f2.ID}; !equalIDs(order["done"], want) {
		t.Fatalf("done order %v want %v", order["done"], want)
	}

	// an archived original is refused
	if err := svc.Archive(done); err != nil {
		t.Fatal(err)
	}
	arch, err := st.GetJobByID(done.ID)
	if err != nil || !arch.Archived() {
		t.Fatalf("archived original: %+v %v", arch, err)
	}
	if _, err := svc.Fork(arch, "arch-fork", ""); !IsRefusal(err) {
		t.Errorf("archived: %v", err)
	}

	// an open job whose tools cannot be resolved, or whose dir is gone, is
	// refused before anything is made
	open, _ := svc.Create("open-job", "", work, "")
	if _, err := st.UpdateJobFields(open.ID, open.Rev, map[string]any{"state": "working", "started_at": int64(1000)}); err != nil {
		t.Fatal(err)
	}
	open, _ = st.GetJobBySlug("open-job")
	noPi := &Service{Store: st, Cfg: Config{Home: home, DefaultDir: work, PiBin: filepath.Join(home, "no-such-pi")}, Tmux: NewTmux()}
	if _, err := noPi.Fork(open, "open-fork", ""); !IsRefusal(err) {
		t.Errorf("no pi: %v", err)
	}
	gone := &store.Job{}
	*gone = *open
	gone.Dir = filepath.Join(work, "gone")
	if _, err := svc.Fork(gone, "open-fork", ""); !IsRefusal(err) {
		t.Errorf("gone dir: %v", err)
	}
	if _, err := st.GetJobBySlug("open-fork"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a refused fork must not exist: %v", err)
	}
}

func TestArchiveStale(t *testing.T) {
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
	defer st.Close()
	work := t.TempDir()
	svc := &Service{Store: st, Cfg: Config{Home: t.TempDir(), DefaultDir: work}, Tmux: NewTmux()}
	put := func(slug, state string) *store.Job {
		t.Helper()
		j, err := svc.Create(slug, "", work, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.UpdateJobFields(j.ID, j.Rev, map[string]any{"state": state, "finished_at": int64(1)}); err != nil {
			t.Fatal(err)
		}
		return j
	}
	put("done-a", "done")
	put("done-b", "done")
	put("busy", "working")
	put("done-parked", "done")
	parked, _ := st.GetJobBySlug("done-parked")
	lane, err := svc.AddLane("later")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetLane(parked, lane.ID); err != nil {
		t.Fatal(err)
	}
	live := put("done-live", "done")
	liveTab := &store.Thread{JobID: live.ID, Name: "done-live", Tmux: FreshSessionName(live) + "-t1"}
	st.CreateThread(liveTab)
	if err := svc.Tmux.NewSession(liveTab.Tmux, work, "w", live.Slug, "sleep 60"); err != nil {
		t.Fatal(err)
	}
	active := func() []string {
		jobs, _ := st.ListJobs()
		var out []string
		for _, j := range jobs {
			out = append(out, j.Slug)
		}
		return out
	}
	sweep := func(after time.Duration) []string {
		t.Helper()
		jobs, _ := st.ListJobs()
		got, err := svc.ArchiveStale(jobs, time.Now().Add(after).Unix())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	if got := sweep(23 * time.Hour); len(got) != 0 {
		t.Fatalf("done for less than a day: archived %v", got)
	}
	if got := sweep(25 * time.Hour); strings.Join(got, " ") != "done-a done-b" {
		t.Fatalf("done for a day: archived %v", got)
	}
	if got := strings.Join(active(), " "); got != "busy done-live done-parked" {
		t.Fatalf("left on the board: %s (a live session stays, and so do a job that is not done and a parked one)", got)
	}
	arch, _ := st.ListArchivedJobs()
	if len(arch) != 2 {
		t.Fatalf("archived: %d", len(arch))
	}
	if err := svc.Unarchive(arch[0]); err != nil {
		t.Fatal(err)
	}
	if got := sweep(time.Hour); len(got) != 0 {
		t.Fatalf("an unarchived job gets a fresh day: archived %v", got)
	}
}

func equalIDs(a, b []int64) bool {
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

func TestFollowSession(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	home, work := t.TempDir(), t.TempDir()
	svc := &Service{Store: st, Cfg: Config{Home: home, DefaultDir: work}, Tmux: NewTmux()}
	d := NewDaemon(svc)
	j, err := svc.Create("mover", "Mover", work, "")
	if err != nil {
		t.Fatal(err)
	}
	jobDir := svc.Cfg.FreshJobDir(j)
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := func(id, parent, text string) string {
		return `{"type":"message","id":"` + id + `","parentId":` + parent + `,"timestamp":"2026-10-29T13:19:00.000Z","message":{"role":"user","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
	}
	header := `{"type":"session","version":3,"id":"0199f2a0-0000-7000-8000-000000000002","timestamp":"2026-10-29T13:19:38.000Z","cwd":"` + work + `"}` + "\n"
	launched := filepath.Join(jobDir, "session.jsonl")
	if err := os.WriteFile(launched, []byte(header+line("a", "null", "see https://example.com/first")), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateJobFields(j.ID, j.Rev, map[string]any{"state": "working", "started_at": int64(100)}); err != nil {
		t.Fatal(err)
	}
	j, _ = st.GetJobBySlug("mover")
	tab := tabOn(st, j, launched)

	// nothing to follow: no path, the launch file (also under another
	// spelling), a file pi has not written yet, a file outside the job dir
	outside := filepath.Join(t.TempDir(), "elsewhere.jsonl")
	if err := os.WriteFile(outside, []byte(header), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", launched, filepath.Join(jobDir, ".", "session.jsonl"), filepath.Join(jobDir, "ghost.jsonl"), outside} {
		if err := d.followThreadSession(j, tab, p); err != nil {
			t.Fatalf("follow %q: %v", p, err)
		}
		if tab.PiSession != launched {
			t.Fatalf("follow %q moved the tab: %+v", p, tab)
		}
	}
	if d.elsewhere[threadKey(j, tab)] != outside {
		t.Errorf("the outside path is remembered so it is logged once: %q", d.elsewhere[threadKey(j, tab)])
	}
	if got, _ := st.GetThread(tab.ID); got.PiSession != launched {
		t.Fatalf("stored tab moved: %+v", got)
	}

	// pi's /fork: a new file beside the launch file holding the branch and
	// then more, named by status.json → the tab follows it
	moved := filepath.Join(jobDir, "2026-10-29T13-19-45-964Z_0199f2a0-0000-7000-8000-000000000003.jsonl")
	body := strings.Replace(header, "000000000002", "000000000003", 1) + line("a", "null", "see https://example.com/first") + line("b", `"a"`, "and https://example.com/moved")
	if err := os.WriteFile(moved, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := d.followThreadSession(j, tab, moved); err != nil {
		t.Fatal(err)
	}
	if tab.PiSession != moved {
		t.Fatalf("tab after the move: %+v", tab)
	}
	if got, _ := st.GetThread(tab.ID); got.PiSession != moved {
		t.Fatalf("stored tab after the move: %+v", got)
	}
	if _, ok := d.elsewhere[threadKey(j, tab)]; ok {
		t.Error("the outside note goes once the tab moved")
	}
	// the same path again changes nothing
	if err := d.followThreadSession(j, tab, moved); err != nil || tab.PiSession != moved {
		t.Fatalf("second follow: %v, %+v", err, tab)
	}
}
