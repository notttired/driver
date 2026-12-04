package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"driver/internal/jobs"
	"driver/internal/store"
)

type fixture struct {
	t          *testing.T
	svc        *jobs.Service
	st         *store.Store
	d          *jobs.Daemon
	mux        *http.ServeMux
	home, work string
}

const (
	sessionHeader = `{"type":"session","version":3,"id":"h"}` + "\n"
	userTurn      = `{"type":"message","id":"u1","parentId":"h","message":{"role":"user","content":"Go."}}` + "\n"
	answeredTurn  = `{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"Done."}],"stopReason":"stop"}}` + "\n"
	failedTurn    = `{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"Connection error."}}` + "\n"
)

func newFixture(t *testing.T, withPi bool) *fixture {
	t.Helper()
	tmux := jobs.NewTmux()
	if withPi && !tmux.Available() {
		t.Skip("tmux not on PATH")
	}
	sock, err := os.MkdirTemp("", "drvtmux")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	t.Setenv("TMUX_TMPDIR", sock)
	t.Setenv("TMUX", "")
	if tmux.Available() {
		t.Cleanup(func() { exec.Command(tmux.Bin(), "kill-server").Run() })
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &fixture{t: t, st: st, home: t.TempDir(), work: t.TempDir(), mux: http.NewServeMux()}
	cfg := jobs.Config{Home: f.home, Port: 7781, DefaultDir: f.work, UserHome: t.TempDir(), Browser: "No Such Browser", Notify: true}
	if withPi {
		cfg.PiBin = filepath.Join(t.TempDir(), "pi")
		os.WriteFile(cfg.PiBin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DRIVER_JOB_DIR/argv\"\ncat > \"$DRIVER_JOB_DIR/typed\"\n"), 0o755)
	}
	f.svc = &jobs.Service{Store: st, Cfg: cfg, Tmux: tmux}
	f.d = jobs.NewDaemon(f.svc)
	New(f.svc, f.d, "test").Register(f.mux)
	return f
}

func (f *fixture) call(method, path, body string, into any) int {
	f.t.Helper()
	rec := httptest.NewRecorder()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	f.mux.ServeHTTP(rec, r)
	if into != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			f.t.Fatalf("%s: %s: %v", path, rec.Body.String(), err)
		}
	}
	return rec.Code
}

func (f *fixture) post(path, body string) (int, map[string]any) {
	f.t.Helper()
	var out map[string]any
	return f.call(http.MethodPost, path, body, &out), out
}

func (f *fixture) board(project string) webBoard {
	f.t.Helper()
	f.svc.Tmux.Invalidate()
	var b webBoard
	if code := f.call(http.MethodGet, "/api/board?project="+project, "", &b); code != http.StatusOK {
		f.t.Fatalf("board %s: %d", project, code)
	}
	return b
}

func (f *fixture) waitFor(what string, ok func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			f.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (f *fixture) project(name string) *store.Job {
	f.t.Helper()
	j, err := f.svc.CreateProject(name, f.work, "", nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return j
}

func (f *fixture) lookup(slug string) *store.Job {
	f.t.Helper()
	j, err := f.svc.Lookup(slug)
	if err != nil {
		f.t.Fatal(err)
	}
	return j
}

func (f *fixture) stored(j *store.Job, th store.Thread) *store.Thread {
	f.t.Helper()
	th.JobID = j.ID
	if _, err := f.st.CreateThread(&th); err != nil {
		f.t.Fatal(err)
	}
	dir := filepath.Join(f.svc.Cfg.FreshJobDir(j), "t"+jsonInt(th.ID))
	os.MkdirAll(dir, 0o755)
	th.PiSession = filepath.Join(dir, "session.jsonl")
	if th.IssueURL != "" || len(th.PRURLs) > 0 {
		f.st.SetThreadWork(th.ID, th.IssueURL, th.PRURLs)
	}
	if err := f.st.UpdateThreadFields(th.ID, map[string]any{"pi_session": th.PiSession, "updated_at": th.UpdatedAt}); err != nil {
		f.t.Fatal(err)
	}
	return &th
}

func (f *fixture) started(j *store.Job, name string) *store.Thread {
	f.t.Helper()
	th, err := f.svc.NewThread(j, name, "")
	if err != nil {
		f.t.Fatal(err)
	}
	f.waitFor(name+"'s pi to start", func() bool { return f.read(th, "argv") != "" })
	return th
}

func (f *fixture) read(th *store.Thread, name string) string {
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(th.PiSession), name))
	return string(b)
}

func (f *fixture) says(th *store.Thread, state string) {
	os.WriteFile(filepath.Join(filepath.Dir(th.PiSession), "status.json"), []byte(`{"state":"`+state+`"}`), 0o644)
}

func (f *fixture) reload(th *store.Thread) *store.Thread {
	f.t.Helper()
	got, err := f.st.GetThread(th.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func on(slug string, th *store.Thread) string {
	return `{"slug":"` + slug + `","thread":` + jsonInt(th.ID) + `}`
}

func cardsOf(b webBoard) map[int64]webCard {
	out := map[int64]webCard{}
	for _, c := range b.Threads {
		out[c.ID] = c
	}
	return out
}

func shown(b webBoard) string {
	var out []string
	for _, c := range b.Threads {
		if !c.Archived {
			out = append(out, c.Name)
		}
	}
	return strings.Join(out, " ")
}

func jsonInt(n int64) string { return strconv.FormatInt(n, 10) }
