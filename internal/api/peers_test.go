package api

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"driver/internal/jobs"
	"driver/internal/store"
)

func TestPeers(t *testing.T) {
	f := newFixture(t, false)
	svc, st, call := f.svc, f.st, f.call
	j := f.project("Multi")
	jobDir := svc.Cfg.FreshJobDir(j)
	os.MkdirAll(jobDir, 0o755)
	own := filepath.Join(jobDir, "session.jsonl")
	line := func(id, parent, role, text string) string {
		return `{"type":"message","id":"` + id + `","parentId":"` + parent + `","message":{"role":"` + role + `","content":[{"type":"text","text":"` + text + `"}],"stopReason":"stop"}}` + "\n"
	}
	header := `{"type":"session","version":3,"id":"h"}` + "\n"
	os.WriteFile(own, []byte(header+line("u1", "h", "user", "Go.")+line("a1", "u1", "assistant", "Done.")), 0o644)
	first := &store.Thread{JobID: j.ID, Name: "Multi", PiSession: own, State: "blocked", CreatedAt: 1}
	st.CreateThread(first)
	ci := &store.Thread{JobID: j.ID, Name: "CI", OpenedFrom: first.ID, State: "blocked"}
	st.CreateThread(ci)
	cidir := filepath.Join(jobDir, "t1")
	os.MkdirAll(cidir, 0o755)
	cis := filepath.Join(cidir, "session.jsonl")
	st.UpdateThreadFields(ci.ID, map[string]any{"pi_session": cis})
	os.WriteFile(cis, []byte(header+line("u1", "h", "user", "Go.")+line("a1", "u1", "assistant", "Done.")+line("u2", "a1", "user", "And CI?")+line("a2", "u2", "assistant", "Green.")), 0o644)

	q := func(dir string) string { return "job_dir=" + url.QueryEscape(dir) }

	var list struct {
		Self    int64             `json:"self"`
		Threads []jobs.ThreadInfo `json:"threads"`
	}
	if code := call("GET", "/api/job/threads?"+q(cidir), "", &list); code != http.StatusOK || list.Self != ci.ID || len(list.Threads) != 2 || list.Threads[0].Name != "Multi" || list.Threads[1].Name != "CI" {
		t.Fatalf("list from a thread: %d %+v", code, list)
	}
	if code := call("GET", "/api/job/threads?"+q(jobDir), "", &list); code != http.StatusOK || list.Self != first.ID {
		t.Fatalf("list from the job's pi: %d %+v", code, list)
	}
	if code := call("GET", "/api/job/threads?"+q("/nowhere"), "", nil); code != http.StatusNotFound {
		t.Fatalf("unknown dir: %d", code)
	}

	var up struct {
		Text    string `json:"text"`
		Carried []struct {
			Thread int64  `json:"thread"`
			Entry  string `json:"entry"`
		} `json:"carried"`
		Peers int `json:"peers"`
	}
	if code := call("POST", "/api/job/threads/update", `{"job_dir":"`+jobDir+`","seen":["h","u1","a1"]}`, &up); code != http.StatusOK {
		t.Fatalf("update: %d %+v", code, up)
	}
	if up.Peers != 1 || !strings.Contains(up.Text, "user: And CI?") || !strings.Contains(up.Text, "CI: Green.") || len(up.Carried) != 2 || up.Carried[0].Thread != ci.ID || up.Carried[0].Entry != "u2" {
		t.Fatalf("update: %+v", up)
	}
	if code := call("POST", "/api/job/threads/update", `{"job_dir":"`+jobDir+`","seen":["h","u1","a1","u2","a2"]}`, &up); code != http.StatusOK || up.Text != "" || len(up.Carried) != 0 {
		t.Fatalf("nothing new: %d %+v", code, up)
	}
	var who struct {
		Self struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			From string `json:"from"`
		} `json:"self"`
	}
	if code := call("POST", "/api/job/threads/update", `{"job_dir":"`+cidir+`","seen":[]}`, &who); code != http.StatusOK || who.Self.ID != ci.ID || who.Self.Name != "CI" || who.Self.From != "Multi" {
		t.Fatalf("the update says who is asking and where it was opened from: %d %+v", code, who)
	}
	if code := call("POST", "/api/job/threads/update", `{"job_dir":"/nowhere","seen":[]}`, nil); code != http.StatusNotFound {
		t.Fatalf("update from an unknown dir: %d", code)
	}

	var hist struct {
		Text string `json:"text"`
	}
	if code := call("GET", "/api/job/threads/history?"+q(jobDir)+"&thread="+jsonInt(ci.ID), "", &hist); code != http.StatusOK || !strings.Contains(hist.Text, "user: And CI?") || !strings.Contains(hist.Text, "assistant: Green.") {
		t.Fatalf("history: %d %+v", code, hist)
	}
	if code := call("GET", "/api/job/threads/history?"+q(cidir)+"&thread="+jsonInt(first.ID), "", &hist); code != http.StatusOK || strings.Contains(hist.Text, "And CI?") {
		t.Fatalf("the job's own history: %d %+v", code, hist)
	}
	if code := call("GET", "/api/job/threads/history?"+q(jobDir)+"&thread=99", "", nil); code != http.StatusNotFound {
		t.Fatalf("history of an unknown thread: %d", code)
	}
	if code := call("GET", "/api/job/threads/history?"+q(jobDir)+"&thread=x", "", nil); code != http.StatusBadRequest {
		t.Fatalf("history with a bad thread: %d", code)
	}

	var named struct {
		Name   string `json:"name"`
		PiName string `json:"pi_name"`
		Error  string `json:"error"`
	}
	if code := call("POST", "/api/job/threads/rename", `{"job_dir":"`+cidir+`","name":"  Topic   E "}`, &named); code != http.StatusOK || named.Name != "Topic E" || named.PiName != "Multi · Topic E" {
		t.Fatalf("a thread names itself: %d %+v", code, named)
	}
	if code := call("GET", "/api/job/threads?"+q(jobDir), "", &list); code != http.StatusOK || list.Threads[1].Name != "Topic E" {
		t.Fatalf("the tab after the rename: %d %+v", code, list)
	}
	if code := call("POST", "/api/job/threads/rename", `{"job_dir":"`+jobDir+`","name":"Topic H"}`, &named); code != http.StatusOK || named.Name != "Topic H" || named.PiName != "Multi · Topic H" {
		t.Fatalf("the job's first tab names itself: %d %+v", code, named)
	}
	if code := call("GET", "/api/job/threads?"+q(cidir), "", &list); code != http.StatusOK || list.Threads[0].Name != "Topic H" || list.Threads[1].Name != "Topic E" {
		t.Fatalf("the tabs after the first tab's rename: %d %+v", code, list)
	}
	if b := f.board("multi"); b.Projects[0].Name != "Multi" || shown(b) != "Topic H Topic E" {
		t.Fatalf("the cards after the renames, and the project's name as it was: %+v %q", b.Projects, shown(b))
	}
	if code := call("POST", "/api/job/threads/rename", `{"job_dir":"`+jobDir+`","name":" "}`, nil); code != http.StatusConflict {
		t.Fatalf("an empty name for the first tab: %d", code)
	}
	if code := call("POST", "/api/job/threads/rename", `{"job_dir":"`+cidir+`","name":"  "}`, nil); code != http.StatusConflict {
		t.Fatalf("an empty name: %d", code)
	}
	if code := call("POST", "/api/job/threads/rename", `{"job_dir":"`+cidir+`","name":"`+strings.Repeat("x", jobs.MaxThreadNameLen+1)+`"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("a long name: %d", code)
	}
	if code := call("POST", "/api/job/threads/rename", `{"job_dir":"/nowhere","name":"Topic E"}`, nil); code != http.StatusNotFound {
		t.Fatalf("a rename from an unknown dir: %d", code)
	}
	if code := call("GET", "/api/job/threads/rename", "", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET rename: %d", code)
	}
}

func TestTabWork(t *testing.T) {
	f := newFixture(t, false)
	call := f.call
	j := f.project("Multi")
	f.stored(j, store.Thread{Name: "Multi", State: "blocked", StartedAt: 1})
	ci := f.stored(j, store.Thread{Name: "CI", State: "blocked", StartedAt: 1})
	cidir := filepath.Dir(ci.PiSession)

	type workReply struct {
		Issue string   `json:"issue"`
		PRs   []string `json:"prs"`
		Error string   `json:"error"`
	}
	set := func(op, url string) (int, workReply) {
		t.Helper()
		var w workReply
		code := call("POST", "/api/job/threads/work", `{"job_dir":"`+cidir+`","op":"`+op+`","url":"`+url+`"}`, &w)
		return code, w
	}
	if code, w := set("show", ""); code != http.StatusOK || w.Issue != "" || len(w.PRs) != 0 {
		t.Fatalf("a tab starts with no work: %d %+v", code, w)
	}
	if code, w := set("issue", "https://github.com/o/r/issues/7#issuecomment-1"); code != http.StatusOK || w.Issue != "https://github.com/o/r/issues/7" {
		t.Fatalf("the tab takes an issue, as its page: %d %+v", code, w)
	}
	if code, w := set("issue", "https://torrent.shopify.io/issues/PG-15"); code != http.StatusOK || w.Issue != "https://torrent.shopify.io/issues/PG-15" {
		t.Fatalf("any link can be the issue, and a new one replaces it: %d %+v", code, w)
	}
	set("add_pr", "https://github.com/o/r/pull/12/files")
	set("add_pr", "https://github.com/o/r/pull/12")
	if code, w := set("add_pr", "https://delta.shopify.io/shop/world/pull/2498984"); code != http.StatusOK ||
		strings.Join(w.PRs, " ") != "https://github.com/o/r/pull/12 https://delta.shopify.io/shop/world/pull/2498984" {
		t.Fatalf("open PRs, each once, as their pull request, in the order added: %d %+v", code, w)
	}
	if code, w := set("remove_pr", "https://github.com/o/r/pull/12#discussion_r1"); code != http.StatusOK || strings.Join(w.PRs, " ") != "https://delta.shopify.io/shop/world/pull/2498984" {
		t.Fatalf("a merged PR is removed: %d %+v", code, w)
	}
	if code, w := set("remove_pr", "https://github.com/o/r/pull/99"); code != http.StatusConflict || w.Error == "" {
		t.Fatalf("removing a PR the tab does not have: %d %+v", code, w)
	}
	for _, bad := range []struct{ op, url string }{{"issue", "not a link"}, {"add_pr", "ftp://x/y"}, {"dance", ""}} {
		if code, _ := set(bad.op, bad.url); code != http.StatusBadRequest {
			t.Fatalf("%s %q: %d", bad.op, bad.url, code)
		}
	}

	if cards := f.board("multi").Threads; len(cards) != 2 || cards[0].Issue != "" || cards[1].Issue != "https://torrent.shopify.io/issues/PG-15" ||
		len(cards[1].PRs) != 1 || cards[1].PRs[0] != "https://delta.shopify.io/shop/world/pull/2498984" {
		t.Fatalf("the board shows each card's work: %+v", cards)
	}
	var up struct {
		Issue string   `json:"issue"`
		PRs   []string `json:"prs"`
	}
	call("POST", "/api/job/threads/update", `{"job_dir":"`+cidir+`","seen":[]}`, &up)
	if up.Issue != "https://torrent.shopify.io/issues/PG-15" || len(up.PRs) != 1 {
		t.Fatalf("the update tells the tab its work: %+v", up)
	}
	if code, w := set("issue", ""); code != http.StatusOK || w.Issue != "" || len(w.PRs) != 1 {
		t.Fatalf("clearing the issue leaves the PRs: %d %+v", code, w)
	}
	if code := call("POST", "/api/job/threads/work", `{"job_dir":"/nowhere","op":"show"}`, nil); code != http.StatusNotFound {
		t.Fatalf("an unknown dir: %d", code)
	}
}
