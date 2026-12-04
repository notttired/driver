package api

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"driver/internal/jobs"
	"driver/internal/store"
)

func TestThreads(t *testing.T) {
	f := newFixture(t, true)
	j := f.project("Multi")

	code, out := f.post("/api/job/thread", `{"slug":"multi","op":"new","name":"  CI ","model":"opus"}`)
	if code != http.StatusOK {
		t.Fatalf("new: %d %v", code, out)
	}
	card := out["thread"].(map[string]any)
	if card["name"] != "CI" || card["state"] != "draft" || card["opened"] != true || card["model"] != "opus" {
		t.Fatalf("NEW THREAD answers its card: %v", card)
	}
	ci, _ := f.svc.LookupThread(j, int64(card["id"].(float64)))
	f.waitFor("CI's pi to start", func() bool { return f.read(ci, "argv") != "" })
	if args := f.read(ci, "argv"); !strings.Contains(args, "--name\nMulti · CI\n") || !strings.Contains(args, "--model\nopus\n") {
		t.Fatalf("a blank thread on the model it names:\n%s", args)
	}
	if code, out := f.post("/api/job/thread", `{"slug":"multi","op":"new"}`); code != http.StatusOK || out["thread"].(map[string]any)["name"] != "thread 2" {
		t.Fatalf("a thread opened without a name: %d %v", code, out)
	}
	docs := f.started(j, "Docs")
	if code, out := f.post("/api/job/thread", `{"slug":"multi","op":"new","name":"`+strings.Repeat("x", jobs.MaxThreadNameLen+1)+`"}`); code != http.StatusBadRequest {
		t.Fatalf("a long name: %d %v", code, out)
	}
	if code, out := f.post("/api/job/thread", `{"slug":"nope","op":"new","name":"x"}`); code != http.StatusNotFound || out["error"] != "no such project" {
		t.Fatalf("an unknown project: %d %v", code, out)
	}

	f.says(ci, "working")
	f.says(docs, "idle")
	f.st.UpdateThreadFields(ci.ID, map[string]any{"state": "working"})
	f.st.UpdateThreadFields(docs.ID, map[string]any{"state": "blocked", "attention_at": int64(5)})
	b := f.board("multi")
	cards := cardsOf(b)
	if cards[ci.ID].State != "working" || cards[docs.ID].State != "blocked" || !cards[docs.ID].Attention || b.Projects[0].Counts["working"] != 1 || b.Projects[0].Counts["blocked"] != 1 {
		t.Fatalf("two threads of one project in different columns at once: %+v", b.Threads)
	}

	if code, out := f.post("/api/stop", on("multi", ci)); code != http.StatusOK {
		t.Fatalf("stop: %d %v", code, out)
	}

	if code, out := f.post("/api/done", on("multi", docs)); code != http.StatusOK {
		t.Fatalf("done: %d %v", code, out)
	}
	f.waitFor("Docs' session to go", func() bool { f.svc.Tmux.Invalidate(); return !f.svc.Tmux.HasSession(docs.Tmux) })
	cards = cardsOf(f.board("multi"))
	if cards[docs.ID].State != "done" || cards[docs.ID].Outcome != "accepted" || cards[docs.ID].Attention || cards[ci.ID].State != "working" || !cards[ci.ID].Live {
		t.Fatalf("done on one thread closes its pi and leaves the project's other threads running: %+v %+v", cards[docs.ID], cards[ci.ID])
	}
	if code, _ := f.post("/api/done", on("multi", docs)); code != http.StatusConflict {
		t.Fatalf("done twice: %d", code)
	}
	if code, _ := f.post("/api/stop", on("multi", docs)); code != http.StatusConflict {
		t.Fatalf("stopping a thread with no pi: %d", code)
	}

	os.WriteFile(docs.PiSession, []byte(sessionHeader+userTurn+answeredTurn), 0o644)
	os.Remove(docs.PiSession[:len(docs.PiSession)-len("session.jsonl")] + "argv")
	if code, out := f.post("/api/reactivate", on("multi", docs)); code != http.StatusOK {
		t.Fatalf("reactivate: %d %v", code, out)
	}
	f.waitFor("Docs' pi to come back", func() bool { return f.read(docs, "argv") != "" })
	if args := f.read(docs, "argv"); !strings.Contains(args, "--session\n"+docs.PiSession+"\n") {
		t.Fatalf("a done thread reactivates on its own conversation:\n%s", args)
	}
	if c := cardsOf(f.board("multi"))[docs.ID]; c.State != "working" || !c.Live {
		t.Fatalf("reactivated: %+v", c)
	}

	if code, out := f.post("/api/kill", on("multi", docs)); code != http.StatusOK {
		t.Fatalf("kill: %d %v", code, out)
	}
	if c := cardsOf(f.board("multi"))[docs.ID]; c.State != "draft" || c.Opened || c.Live {
		t.Fatalf("cancelled back to a draft that is not started: %+v", c)
	}
	if code, out := f.post("/api/job/thread", `{"slug":"multi","op":"model","id":`+jsonInt(docs.ID)+`,"model":"sonnet"}`); code != http.StatusOK {
		t.Fatalf("model: %d %v", code, out)
	}
	if code, _ := f.post("/api/job/thread", `{"slug":"multi","op":"model","id":`+jsonInt(ci.ID)+`,"model":"sonnet"}`); code != http.StatusConflict {
		t.Fatalf("an open thread's model: %d", code)
	}
	os.Remove(docs.PiSession[:len(docs.PiSession)-len("session.jsonl")] + "argv")
	if code, out := f.post("/api/queue", on("multi", docs)); code != http.StatusOK {
		t.Fatalf("start: %d %v", code, out)
	}
	f.waitFor("Docs' pi to start again", func() bool { return f.read(docs, "argv") != "" })
	if args := f.read(docs, "argv"); !strings.Contains(args, "--model\nsonnet\n") {
		t.Fatalf("started on the model it was given:\n%s", args)
	}
	if code, _ := f.post("/api/queue", on("multi", docs)); code != http.StatusConflict {
		t.Fatalf("start twice: %d", code)
	}

	if code, _ := f.post("/api/archive", on("multi", ci)); code != http.StatusConflict {
		t.Fatalf("archiving a working thread: %d", code)
	}
	f.post("/api/done", on("multi", docs))
	if code, out := f.post("/api/archive", on("multi", docs)); code != http.StatusOK {
		t.Fatalf("archive: %d %v", code, out)
	}
	if c := cardsOf(f.board("multi"))[docs.ID]; !c.Archived || c.State != "done" {
		t.Fatalf("archived: %+v", c)
	}
	if code, out := f.post("/api/unarchive", on("multi", docs)); code != http.StatusOK {
		t.Fatalf("unarchive: %d %v", code, out)
	}
	if c := cardsOf(f.board("multi"))[docs.ID]; c.Archived || c.State != "done" {
		t.Fatalf("unarchived: %+v", c)
	}
	if code, _ := f.post("/api/delete", on("multi", docs)); code != http.StatusConflict {
		t.Fatalf("deleting a thread that is not archived: %d", code)
	}
	f.post("/api/archive", on("multi", docs))
	if code, out := f.post("/api/delete", on("multi", docs)); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, out)
	}
	if _, ok := cardsOf(f.board("multi"))[docs.ID]; ok {
		t.Fatal("a deleted thread is gone from the board")
	}

	f.says(ci, "idle")
	f.st.UpdateThreadFields(ci.ID, map[string]any{"state": "blocked"})
	os.WriteFile(ci.PiSession, []byte(sessionHeader+userTurn+failedTurn), 0o644)
	if c := cardsOf(f.board("multi"))[ci.ID]; c.State != "blocked" || !c.Retryable || c.Pi.Error != "Connection error." {
		t.Fatalf("a thread whose turn failed can be retried: %+v %+v", c, c.Pi)
	}
	if code, out := f.post("/api/retry", on("multi", ci)); code != http.StatusOK {
		t.Fatalf("retry: %d %v", code, out)
	}
	f.waitFor("continue typed into CI's pane", func() bool { return strings.Contains(f.read(ci, "typed"), "continue\n") })

	for _, verb := range []string{"queue", "stop", "done", "kill", "reactivate", "retry", "archive", "unarchive", "delete", "review", "watch"} {
		if code, out := f.post("/api/"+verb, `{"slug":"multi"}`); code != http.StatusBadRequest || out["error"] != "thread must be a thread id" {
			t.Fatalf("%s needs a thread: %d %v", verb, code, out)
		}
		if code, out := f.post("/api/"+verb, `{"slug":"multi","thread":99}`); code != http.StatusNotFound || out["error"] != "no such thread" {
			t.Fatalf("%s on an unknown thread: %d %v", verb, code, out)
		}
		if code, out := f.post("/api/"+verb, `{"slug":"nope","thread":`+jsonInt(ci.ID)+`}`); code != http.StatusNotFound || out["error"] != "no such project" {
			t.Fatalf("%s on an unknown project: %d %v", verb, code, out)
		}
		if code := f.call(http.MethodGet, "/api/"+verb, "", nil); code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s: %d", verb, code)
		}
	}
	other := f.project("Other")
	theirs := f.stored(other, store.Thread{Name: "X", State: "blocked"})
	if code, _ := f.post("/api/done", on("multi", theirs)); code != http.StatusNotFound {
		t.Fatalf("another project's thread: %d", code)
	}
	for _, gone := range []string{"/api/job/fork", "/api/job/create", "/api/job/form", "/api/job/saveform", "/api/job/rename"} {
		if code := f.call(http.MethodPost, gone, `{"slug":"multi"}`, nil); code != http.StatusNotFound {
			t.Fatalf("%s is gone: %d", gone, code)
		}
	}
}

func TestForkRenameConversation(t *testing.T) {
	f := newFixture(t, true)
	j := f.project("Multi")
	a, b := f.started(j, "A"), f.started(j, "B")
	os.WriteFile(a.PiSession, []byte(sessionHeader+userTurn+answeredTurn), 0o644)
	for _, th := range []*store.Thread{a, b} {
		f.st.UpdateThreadFields(th.ID, map[string]any{"state": "blocked"})
		f.st.AppendCard(j.ID, "blocked", th.ID)
	}

	code, out := f.post("/api/job/thread", `{"slug":"multi","op":"fork","id":`+jsonInt(a.ID)+`}`)
	if code != http.StatusOK {
		t.Fatalf("fork: %d %v", code, out)
	}
	card := out["thread"].(map[string]any)
	if card["name"] != "thread 3" || card["state"] != "blocked" || card["from"] != float64(a.ID) || card["live"] != true {
		t.Fatalf("a fork answers its card: %v", card)
	}
	fork, _ := f.svc.LookupThread(j, int64(card["id"].(float64)))
	if got := shown(f.board("multi")); got != "A thread 3 B" {
		t.Fatalf("a fork is a second card after its source: %q", got)
	}
	f.waitFor("the fork's pi to start", func() bool { return f.read(fork, "argv") != "" })
	if copied := f.read(fork, "session.jsonl"); !strings.Contains(copied, userTurn) || !strings.Contains(copied, `copy of thread \"A\"`) {
		t.Fatalf("its conversation is its source's, ending with the fork note:\n%s", copied)
	}
	if code, out := f.post("/api/job/thread", `{"slug":"multi","op":"fork","id":99}`); code != http.StatusNotFound || out["error"] != "no such thread" {
		t.Fatalf("forking an unknown thread: %d %v", code, out)
	}
	if code, _ := f.post("/api/job/thread", `{"slug":"multi","op":"fork"}`); code != http.StatusBadRequest {
		t.Fatalf("fork needs its source: %d", code)
	}

	if code, out := f.post("/api/job/thread", `{"slug":"multi","op":"rename","id":`+jsonInt(b.ID)+`,"name":" Topic  E "}`); code != http.StatusOK {
		t.Fatalf("rename: %d %v", code, out)
	}
	if got := shown(f.board("multi")); got != "A thread 3 Topic E" {
		t.Fatalf("renamed: %q", got)
	}
	if code, _ := f.post("/api/job/thread", `{"slug":"multi","op":"rename","id":`+jsonInt(b.ID)+`,"name":" "}`); code != http.StatusConflict {
		t.Fatalf("an empty name: %d", code)
	}
	if code, out := f.post("/api/job/thread", `{"slug":"multi","op":"close","id":`+jsonInt(b.ID)+`}`); code != http.StatusBadRequest || out["error"] != "op must be new, fork, rename or model" {
		t.Fatalf("an op that is gone: %d %v", code, out)
	}

	var conv webConversation
	if code := f.call(http.MethodGet, "/api/job/conversation?slug=multi&thread="+jsonInt(a.ID), "", &conv); code != http.StatusOK || len(conv.Messages) != 2 || conv.Messages[1].Text != "Done." {
		t.Fatalf("a thread's conversation: %d %+v", code, conv)
	}
	if code := f.call(http.MethodGet, "/api/job/conversation?slug=multi&thread="+jsonInt(b.ID), "", &conv); code != http.StatusOK || len(conv.Messages) != 0 {
		t.Fatalf("a thread that has said nothing: %d %+v", code, conv)
	}
	for path, want := range map[string]int{
		"/api/job/conversation?slug=multi":           http.StatusBadRequest,
		"/api/job/conversation?slug=multi&thread=99": http.StatusNotFound,
		"/api/job/conversation?slug=nope&thread=1":   http.StatusNotFound,
		"/api/term?slug=multi":                       http.StatusBadRequest,
		"/api/term?slug=multi&thread=99":             http.StatusNotFound,
	} {
		if code := f.call(http.MethodGet, path, "", nil); code != want {
			t.Fatalf("GET %s: %d want %d", path, code, want)
		}
	}
	f.post("/api/done", on("multi", b))
	if code := f.call(http.MethodGet, "/api/term?slug=multi&thread="+jsonInt(b.ID), "", nil); code != http.StatusConflict {
		t.Fatalf("the pane of a thread with no session: %d", code)
	}
}

func TestReviewAndWatch(t *testing.T) {
	f := newFixture(t, true)
	for _, verb := range []struct {
		name, path, prompt, opening string
		says                        []string
	}{
		{"R", "/api/review", jobs.ReviewPrompt, "Get an adversarial review of your work", []string{
			"Spawn the ae-deep-reviewer subagent",
			"Do not change any code until I say which findings to fix",
		}},
		{"W", "/api/watch", jobs.WatchPrompt, "Get it merged", []string{
			"Do not stop before it is merged",
			"fix it and push",
			"make the change and reply",
			"fix the reason and merge again",
			"Ask me only about a critical design decision",
		}},
	} {
		t.Run(verb.path, func(t *testing.T) {
			j := f.project(verb.name)
			asked := func(th *store.Thread) int { return strings.Count(f.read(th, "typed"), verb.opening) }
			end := verb.prompt[strings.LastIndex(verb.prompt, "\n")+1:]
			first, ci := f.started(j, "first"), f.started(j, "CI")
			if code, out := f.post(verb.path, on(j.Slug, ci)); code != http.StatusOK {
				t.Fatalf("on a thread: %d %v", code, out)
			}
			f.waitFor("the prompt sent in the thread's pane", func() bool { return strings.Contains(f.read(ci, "typed"), end) })
			if asked(ci) != 1 || asked(first) != 0 {
				t.Fatalf("only the thread asked gets the prompt: CI %d, first %d", asked(ci), asked(first))
			}
			for _, want := range verb.says {
				if !strings.Contains(f.read(ci, "typed"), want) {
					t.Fatalf("the prompt says %q:\n%s", want, f.read(ci, "typed"))
				}
			}
			b := f.board(j.Slug)
			if c := cardsOf(b)[ci.ID]; c.State != "draft" || c.Lane != 0 {
				t.Fatalf("the card stays where its state puts it: %+v", c)
			}
			if got := strings.Join(b.Columns, " "); got != "draft working blocked done" {
				t.Fatalf("no column of its own: %q", got)
			}
			f.post("/api/done", on(j.Slug, ci))
			os.Remove(ci.PiSession[:len(ci.PiSession)-len("session.jsonl")] + "argv")
			if code, _ := f.post(verb.path, on(j.Slug, ci)); code != http.StatusConflict {
				t.Fatalf("a done thread has no pi to ask: %d", code)
			}
			if done := f.reload(ci); done.State != "done" || f.read(ci, "argv") != "" {
				t.Fatalf("a done thread is left done, its pi not started again: %+v", done)
			}
		})
	}
	if code := f.call(http.MethodPost, "/api/watch-prompt", `{"text":"Watch it."}`, nil); code != http.StatusNotFound {
		t.Fatalf("the watch prompt is not editable: %d", code)
	}
}
