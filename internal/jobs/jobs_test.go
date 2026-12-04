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

func TestDisplayStateAndObserve(t *testing.T) {
	now := int64(1_000_000)
	cases := []struct {
		name            string
		th              store.Thread
		live            bool
		st              *pi.Status
		wantState, want string // derived state, pi state
		reason          string
	}{
		{"exited", store.Thread{State: "working", StartedAt: now - 10}, false, &pi.Status{State: "working"}, "blocked", "exited", "exited"},
		{"working", store.Thread{State: "blocked"}, true, &pi.Status{State: "working", Tool: "bash"}, "working", "working", ""},
		{"idle", store.Thread{State: "working"}, true, &pi.Status{State: "idle"}, "blocked", "idle", "idle"},
		{"dialog", store.Thread{State: "working"}, true, &pi.Status{State: "dialog"}, "blocked", "dialog", "dialog"},
		{"aborted", store.Thread{State: "working"}, true, &pi.Status{State: "aborted"}, "blocked", "aborted", "aborted"},
		{"starting", store.Thread{State: "working", StartedAt: now - 30}, true, nil, "working", "starting", ""},
		{"silent", store.Thread{State: "working", StartedAt: now - 200}, true, nil, "blocked", "silent", "silent"},
		// a fork: its own pi is booting; the card stays in BLOCKED
		{"blocked starting", store.Thread{State: "blocked", StartedAt: now - 3}, true, nil, "blocked", "starting", ""},
		// an opened draft: pi at its prompt, nothing sent — stays in DRAFT
		{"ready starting", store.Thread{State: "ready", StartedAt: now - 3}, true, nil, "ready", "starting", ""},
		{"ready", store.Thread{State: "ready", StartedAt: now - 300}, true, &pi.Status{State: "ready"}, "ready", "ready", ""},
		{"ready silent", store.Thread{State: "ready", StartedAt: now - 300}, true, nil, "blocked", "silent", "silent"},
		{"ready exited", store.Thread{State: "ready", StartedAt: now - 10}, false, nil, "blocked", "exited", "exited"},
		{"ready briefed", store.Thread{State: "ready"}, true, &pi.Status{State: "working", Tool: "read"}, "working", "working", ""},
		{"ready dialog", store.Thread{State: "ready"}, true, &pi.Status{State: "dialog"}, "blocked", "dialog", "dialog"},
		// pi reporting ready from a working thread (a /new in the pane) is a draft again
		{"working to ready", store.Thread{State: "working"}, true, &pi.Status{State: "ready"}, "ready", "ready", ""},
	}
	for _, c := range cases {
		o := ObserveThread(c.th.State, c.th.StartedAt, c.live, c.st, now)
		if o.State != c.wantState {
			t.Errorf("%s: state %q want %q", c.name, o.State, c.wantState)
		}
		if o.Pi == nil || o.Pi.State != c.want || o.Pi.Reason != c.reason {
			t.Errorf("%s: pi = %+v", c.name, o.Pi)
		}
	}
	if DisplayState(&store.Thread{State: ""}) != "draft" || DisplayState(&store.Thread{State: "weird"}) != "draft" || DisplayState(&store.Thread{State: "blocked"}) != "blocked" || DisplayState(&store.Thread{State: "ready"}) != "draft" {
		t.Error("DisplayState")
	}
	if BoardColumn(&store.Thread{State: "working", LaneID: 4}) != "lane:4" || BoardColumn(&store.Thread{State: "working"}) != "working" {
		t.Error("BoardColumn")
	}
	if Live(&store.Thread{State: ""}) || !Live(&store.Thread{State: "ready"}) || Live(&store.Thread{State: "done"}) || Live(&store.Thread{State: "blocked", ArchivedAt: 1}) {
		t.Error("Live")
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
	tab.Model = "opus"
	if cmd := cfg.ThreadLaunchCommand(j, tab, "pi", "/d/session.jsonl"); !strings.Contains(cmd, "--model 'opus'") || strings.Contains(cmd, "it'") {
		t.Fatalf("a thread with a model of its own: %s", cmd)
	}
	tab.Model = ""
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
	j, err := svc.CreateProject("Mover", work, "", nil)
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
