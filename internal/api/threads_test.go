package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"driver/internal/jobs"
	"driver/internal/store"
)

func TestThreads(t *testing.T) {
	tmux := jobs.NewTmux()
	if !tmux.Available() {
		t.Skip("tmux not on PATH")
	}
	sock, err := os.MkdirTemp("", "drvtmux")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	t.Setenv("TMUX_TMPDIR", sock)
	t.Setenv("TMUX", "")
	t.Cleanup(func() {
		for _, s := range []string{"drv-multi-1", "drv-multi-1-t1", "drv-multi-1-t2", "drv-multi-1-t3"} {
			tmux.KillSession(s)
		}
	})

	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	home, work := t.TempDir(), t.TempDir()
	fakePi := filepath.Join(t.TempDir(), "pi")
	os.WriteFile(fakePi, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DRIVER_JOB_DIR/argv\"\ncat > \"$DRIVER_JOB_DIR/typed\"\n"), 0o755)
	svc := &jobs.Service{Store: st, Cfg: jobs.Config{Home: home, Port: 7781, PiBin: fakePi}, Tmux: tmux}
	a := New(svc, jobs.NewDaemon(svc), "test")
	mux := http.NewServeMux()
	a.Register(mux)

	post := func(path, body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %s: %v", path, rec.Body.String(), err)
		}
		return rec.Code, out
	}
	get := func(path string, into any) int {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("%s: %s: %v", path, rec.Body.String(), err)
			}
		}
		return rec.Code
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	j, err := svc.Create("multi", "Multi", work, "")
	if err != nil {
		t.Fatal(err)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"open","name":"CI"}`); code != http.StatusConflict {
		t.Fatalf("a thread on a not-started job: %d %v", code, out)
	}
	if err := svc.Submit(j); err != nil {
		t.Fatal(err)
	}
	j, _ = st.GetJobBySlug("multi")
	first, err := svc.FirstTab(j)
	if err != nil {
		t.Fatal(err)
	}
	jobDir := filepath.Dir(first.PiSession)
	os.WriteFile(first.PiSession, []byte(`{"type":"session","version":3,"id":"h"}`+"\n"+
		`{"type":"message","id":"u1","parentId":"h","message":{"role":"user","content":"Go."}}`+"\n"+
		`{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"Done."}],"stopReason":"stop"}}`+"\n"), 0o644)
	os.WriteFile(filepath.Join(jobDir, "status.json"), []byte(`{"state":"idle"}`), 0o644)
	st.UpdateJobFields(j.ID, j.Rev, map[string]any{"state": "blocked"})

	var b webBoard
	get("/api/board", &b)
	if len(b.Jobs) != 1 || len(b.Jobs[0].Threads) != 1 || b.Jobs[0].Threads[0].ID != first.ID || b.Jobs[0].Threads[0].Name != "Multi" || !b.Jobs[0].Threads[0].Live {
		t.Fatalf("START opens the job's first tab: %+v", b.Jobs[0].Threads)
	}

	code, out := post("/api/job/thread", `{"slug":"multi","op":"open","name":"  CI "}`)
	if code != http.StatusOK {
		t.Fatalf("open: %d %v", code, out)
	}
	th := out["thread"].(map[string]any)
	id := int64(th["id"].(float64))
	if id == 0 || th["name"] != "CI" || th["live"] != true {
		t.Fatalf("open: %v", out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"open","name":"   "}`); code != http.StatusConflict {
		t.Fatalf("a nameless thread: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"open","name":"`+strings.Repeat("x", 61)+`"}`); code != http.StatusBadRequest {
		t.Fatalf("a long name: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"open","from":99,"name":"x"}`); code != http.StatusNotFound {
		t.Fatalf("from an unknown thread: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"nope","op":"open","name":"x"}`); code != http.StatusNotFound {
		t.Fatalf("unknown job: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"dance","id":`+jsonInt(id)+`}`); code != http.StatusBadRequest {
		t.Fatalf("unknown op: %d %v", code, out)
	}

	get("/api/board", &b)
	threads := b.Jobs[0].Threads
	if len(threads) != 2 || threads[1].ID != id || threads[1].Name != "CI" || !threads[1].Live || threads[1].Pi == nil || threads[1].Pi.State != "starting" {
		t.Fatalf("threads on the board: %+v", threads)
	}

	tdir := filepath.Join(filepath.Dir(jobDir), "t"+jsonInt(id))
	waitFor("the thread's pi to start", func() bool { _, err := os.Stat(filepath.Join(tdir, "argv")); return err == nil })

	// the thread's record and pane
	var conv webConversation
	if code := get("/api/job/conversation?slug=multi&thread="+jsonInt(id), &conv); code != http.StatusOK || len(conv.Messages) != 2 || conv.Messages[1].Text != "Done." {
		t.Fatalf("the thread's record starts as a copy: %d %+v", code, conv)
	}
	os.WriteFile(filepath.Join(tdir, "session.jsonl"), []byte(`{"type":"session","version":3,"id":"h2"}`+"\n"+
		`{"type":"message","id":"u1","parentId":"h2","message":{"role":"user","content":"Go."}}`+"\n"), 0o644)
	if get("/api/job/conversation?slug=multi&thread="+jsonInt(id), &conv); len(conv.Messages) != 1 || !conv.Pending {
		t.Fatalf("the thread's own record: %+v", conv)
	}
	if get("/api/job/conversation?slug=multi", &conv); len(conv.Messages) != 2 {
		t.Fatalf("the job's record is the first thread's: %+v", conv)
	}
	if code := get("/api/job/conversation?slug=multi&thread=99", nil); code != http.StatusNotFound {
		t.Fatalf("the record of an unknown thread: %d", code)
	}
	if code := get("/api/term?slug=multi&thread=99", nil); code != http.StatusNotFound {
		t.Fatalf("the pane of an unknown thread: %d", code)
	}

	if code, out := post("/api/job/thread", `{"slug":"multi","op":"rename","id":`+jsonInt(id)+`,"name":"CI and more"}`); code != http.StatusOK {
		t.Fatalf("rename: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"rename","id":0,"name":"Topic I"}`); code != http.StatusOK {
		t.Fatalf("rename the first tab: %d %v", code, out)
	}
	if get("/api/board", &b); b.Jobs[0].Threads[0].Name != "Topic I" || b.Jobs[0].Name != "Multi" {
		t.Fatalf("the first tab renamed, the card not: %+v %+v", b.Jobs[0].Name, b.Jobs[0].Threads)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"stop","id":0}`); code != http.StatusOK {
		t.Fatalf("stop the first tab: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"stop","id":`+jsonInt(id)+`}`); code != http.StatusOK {
		t.Fatalf("stop: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"retry","id":`+jsonInt(id)+`}`); code != http.StatusConflict {
		t.Fatalf("retry a thread with nothing to retry: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"close","id":`+jsonInt(id)+`}`); code != http.StatusOK {
		t.Fatalf("close: %d %v", code, out)
	}
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"close","id":`+jsonInt(id)+`}`); code != http.StatusConflict {
		t.Fatalf("close twice: %d %v", code, out)
	}
	get("/api/board", &b)
	if len(b.Jobs[0].Threads) != 1 {
		t.Fatalf("a closed thread leaves the tabs: %+v", b.Jobs[0].Threads)
	}

	// the first tab closes like any other, while another is open
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"close","id":`+jsonInt(first.ID)+`}`); code != http.StatusConflict {
		t.Fatalf("the last tab stays: %d %v", code, out)
	}
	code, out = post("/api/job/thread", `{"slug":"multi","op":"open","name":"Second"}`)
	if code != http.StatusOK {
		t.Fatalf("open: %d %v", code, out)
	}
	second := int64(out["thread"].(map[string]any)["id"].(float64))
	if code, out := post("/api/job/thread", `{"slug":"multi","op":"close","id":`+jsonInt(first.ID)+`}`); code != http.StatusOK {
		t.Fatalf("close the first tab: %d %v", code, out)
	}
	get("/api/board", &b)
	if len(b.Jobs[0].Threads) != 1 || b.Jobs[0].Threads[0].ID != second || b.Jobs[0].Threads[0].Name != "Second" {
		t.Fatalf("the other tab stays as it was: %+v", b.Jobs[0].Threads)
	}
	if code := get("/api/job/conversation?slug=multi&thread="+jsonInt(first.ID), &conv); code != http.StatusOK || len(conv.Messages) != 2 {
		t.Fatalf("the closed first tab's record is still readable: %d %+v", code, conv)
	}
	if code := get("/api/job/conversation?slug=multi&thread="+jsonInt(id), &conv); code != http.StatusOK || len(conv.Messages) != 1 {
		t.Fatalf("a closed thread's record is still readable: %d %+v", code, conv)
	}
}

func TestReviewAndWatch(t *testing.T) {
	tmux := jobs.NewTmux()
	if !tmux.Available() {
		t.Skip("tmux not on PATH")
	}
	sock, err := os.MkdirTemp("", "drvtmux")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	t.Setenv("TMUX_TMPDIR", sock)
	t.Setenv("TMUX", "")

	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	home, work := t.TempDir(), t.TempDir()
	fakePi := filepath.Join(t.TempDir(), "pi")
	os.WriteFile(fakePi, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DRIVER_JOB_DIR/argv\"\ncat > \"$DRIVER_JOB_DIR/typed\"\n"), 0o755)
	svc := &jobs.Service{Store: st, Cfg: jobs.Config{Home: home, Port: 7781, PiBin: fakePi}, Tmux: tmux}
	a := New(svc, jobs.NewDaemon(svc), "test")
	mux := http.NewServeMux()
	a.Register(mux)
	call := func(method, path, body string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code
	}
	read := func(dir, name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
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

	for _, verb := range []struct {
		slug, path, prompt, opening string
		says                        []string
	}{
		{"r", "/api/review", jobs.ReviewPrompt, "Get an adversarial review of your work", []string{
			"Spawn the ae-deep-reviewer subagent",
			"Do not change any code until I say which findings to fix",
		}},
		{"w", "/api/watch", jobs.WatchPrompt, "Get it merged", []string{
			"Do not stop before it is merged",
			"fix it and push",
			"make the change and reply",
			"fix the reason and merge again",
			"Ask me only about a critical design decision",
		}},
	} {
		t.Run(verb.path, func(t *testing.T) {
			asked := func(dir string) int { return strings.Count(read(dir, "typed"), verb.opening) }
			end := verb.prompt[strings.LastIndex(verb.prompt, "\n")+1:]
			body := func(thread int64) string { return `{"slug":"` + verb.slug + `","thread":` + jsonInt(thread) + `}` }

			j, err := svc.Create(verb.slug, "", work, "")
			if err != nil {
				t.Fatal(err)
			}
			if code := call("POST", verb.path, body(0)); code != http.StatusConflict {
				t.Fatalf("a job with no pi: %d", code)
			}
			if err := svc.Submit(j); err != nil {
				t.Fatal(err)
			}
			j, _ = st.GetJobBySlug(verb.slug)
			first, err := svc.FirstTab(j)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { tmux.KillSession(jobs.ThreadSessionName(j, first)) })
			jobDir := filepath.Dir(first.PiSession)
			waitFor("pi to start", func() bool { return read(jobDir, "argv") != "" })

			if code := call("POST", verb.path, `{"slug":"`+verb.slug+`"}`); code != http.StatusOK {
				t.Fatalf("on the job's own pi: %d", code)
			}
			waitFor("the prompt sent in the job's pane", func() bool { return strings.Contains(read(jobDir, "typed"), end) })
			if asked(jobDir) != 1 {
				t.Fatalf("the job's pi is asked once:\n%s", read(jobDir, "typed"))
			}
			for _, want := range verb.says {
				if !strings.Contains(read(jobDir, "typed"), want) {
					t.Fatalf("the prompt says %q:\n%s", want, read(jobDir, "typed"))
				}
			}

			th, err := svc.OpenThread(j, 0, "CI")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { tmux.KillSession(jobs.ThreadSessionName(j, th)) })
			tdir := filepath.Dir(th.PiSession)
			waitFor("the thread's pi to start", func() bool { return read(tdir, "argv") != "" })
			if code := call("POST", verb.path, body(th.ID)); code != http.StatusOK {
				t.Fatalf("on a thread: %d", code)
			}
			waitFor("the prompt sent in the thread's pane", func() bool { return strings.Contains(read(tdir, "typed"), end) })
			if asked(tdir) != 1 || asked(jobDir) != 1 {
				t.Fatalf("only the tab asked gets the prompt: thread %d, job %d", asked(tdir), asked(jobDir))
			}

			var b webBoard
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/board", nil))
			if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
				t.Fatal(err)
			}
			for _, card := range b.Jobs {
				if card.Slug == verb.slug && (card.State != "draft" || card.Lane != 0) {
					t.Fatalf("the card stays where its state puts it: %+v", card)
				}
			}
			if got := strings.Join(b.Columns, " "); got != "draft working blocked done" {
				t.Fatalf("no column of its own: %q", got)
			}

			if code := call("POST", verb.path, body(99)); code != http.StatusNotFound {
				t.Fatalf("an unknown thread: %d", code)
			}
			if code := call("POST", verb.path, `{"slug":"nope"}`); code != http.StatusNotFound {
				t.Fatalf("an unknown job: %d", code)
			}
			if code := call("GET", verb.path, ""); code != http.StatusMethodNotAllowed {
				t.Fatalf("GET: %d", code)
			}
			if err := svc.CloseThread(j, th); err != nil {
				t.Fatal(err)
			}
			if code := call("POST", verb.path, body(th.ID)); code != http.StatusConflict {
				t.Fatalf("a closed thread: %d", code)
			}
			j, _ = st.GetJobBySlug(verb.slug)
			if err := svc.Done(j); err != nil {
				t.Fatal(err)
			}
			os.Remove(filepath.Join(jobDir, "argv"))
			if code := call("POST", verb.path, body(0)); code != http.StatusConflict {
				t.Fatalf("a done job has no pi to ask: %d", code)
			}
			if done, _ := st.GetJobBySlug(verb.slug); done.State != "done" || read(jobDir, "argv") != "" {
				t.Fatalf("a done job is left done, its pi not started again: %+v", done)
			}
		})
	}
	if code := call("POST", "/api/watch-prompt", `{"text":"Watch it."}`); code != http.StatusNotFound {
		t.Fatalf("the watch prompt is not editable: %d", code)
	}
}

func TestThreadRestoreAndOrder(t *testing.T) {
	tmux := jobs.NewTmux()
	if !tmux.Available() {
		t.Skip("tmux not on PATH")
	}
	sock, err := os.MkdirTemp("", "drvtmux")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	t.Setenv("TMUX_TMPDIR", sock)
	t.Setenv("TMUX", "")
	t.Cleanup(func() {
		for _, s := range []string{"drv-multi-1", "drv-multi-1-t1", "drv-multi-1-t2"} {
			tmux.KillSession(s)
		}
	})

	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	home, work := t.TempDir(), t.TempDir()
	fakePi := filepath.Join(t.TempDir(), "pi")
	os.WriteFile(fakePi, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DRIVER_JOB_DIR/argv\"\ncat > \"$DRIVER_JOB_DIR/typed\"\n"), 0o755)
	svc := &jobs.Service{Store: st, Cfg: jobs.Config{Home: home, Port: 7781, PiBin: fakePi}, Tmux: tmux}
	a := New(svc, jobs.NewDaemon(svc), "test")
	mux := http.NewServeMux()
	a.Register(mux)
	post := func(body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/job/thread", strings.NewReader(body)))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %s: %v", body, rec.Body.String(), err)
		}
		return rec.Code, out
	}
	tabs := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/board", nil))
		var b webBoard
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			t.Fatalf("%s: %v", rec.Body.String(), err)
		}
		names := []string{}
		for _, tab := range b.Jobs[0].Threads {
			names = append(names, tab.Name)
		}
		return strings.Join(names, " ")
	}
	opened := func(name string) string {
		t.Helper()
		code, out := post(`{"slug":"multi","op":"open","name":"` + name + `"}`)
		if code != http.StatusOK {
			t.Fatalf("open %s: %d %v", name, code, out)
		}
		return jsonInt(int64(out["thread"].(map[string]any)["id"].(float64)))
	}

	j, err := svc.Create("multi", "Multi", work, "")
	if err != nil {
		t.Fatal(err)
	}
	if code, out := post(`{"slug":"multi","op":"restore"}`); code != http.StatusConflict {
		t.Fatalf("restore on a not-started job: %d %v", code, out)
	}
	if err := svc.Submit(j); err != nil {
		t.Fatal(err)
	}
	j, _ = st.GetJobBySlug("multi")
	firstTab, err := svc.FirstTab(j)
	if err != nil {
		t.Fatal(err)
	}
	first := jsonInt(firstTab.ID)
	ci, docs := opened("CI"), opened("Docs")
	if got := tabs(); got != "Multi CI Docs" {
		t.Fatalf("as opened: %q", got)
	}

	if code, out := post(`{"slug":"multi","op":"order","order":[` + docs + `,` + first + `,` + ci + `]}`); code != http.StatusOK {
		t.Fatalf("order: %d %v", code, out)
	}
	if got := tabs(); got != "Docs Multi CI" {
		t.Fatalf("rearranged, the first tab too: %q", got)
	}
	if code, out := post(`{"slug":"multi","op":"order","order":"Docs"}`); code != http.StatusBadRequest {
		t.Fatalf("a bad order: %d %v", code, out)
	}
	if code, out := post(`{"slug":"nope","op":"order","order":[0]}`); code != http.StatusNotFound {
		t.Fatalf("order on an unknown job: %d %v", code, out)
	}

	if code, out := post(`{"slug":"multi","op":"close","id":` + docs + `}`); code != http.StatusOK {
		t.Fatalf("close: %d %v", code, out)
	}
	if got := tabs(); got != "Multi CI" {
		t.Fatalf("closed: %q", got)
	}
	code, out := post(`{"slug":"multi","op":"restore"}`)
	if code != http.StatusOK {
		t.Fatalf("restore: %d %v", code, out)
	}
	if th := out["thread"].(map[string]any); jsonInt(int64(th["id"].(float64))) != docs || th["name"] != "Docs" || th["live"] != true {
		t.Fatalf("the tab closed last comes back: %v", out)
	}
	if got := tabs(); got != "Docs Multi CI" {
		t.Fatalf("in the slot it had: %q", got)
	}
	if code, out := post(`{"slug":"multi","op":"restore"}`); code != http.StatusConflict || !strings.Contains(out["error"].(string), "no closed tab") {
		t.Fatalf("nothing left to bring back: %d %v", code, out)
	}
	if code, out := post(`{"slug":"nope","op":"restore"}`); code != http.StatusNotFound {
		t.Fatalf("restore on an unknown job: %d %v", code, out)
	}
}
