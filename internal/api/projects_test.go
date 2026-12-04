package api

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"driver/internal/jobs"
	"driver/internal/store"
)

func tabs(b webBoard) string {
	out := make([]string, len(b.Projects))
	for i, p := range b.Projects {
		out[i] = p.Slug
	}
	return strings.Join(out, " ")
}

func TestProjects(t *testing.T) {
	f := newFixture(t, true)
	project := func(body string) (int, map[string]any) { return f.post("/api/project", body) }

	code, out := project(`{"op":"create"}`)
	if code != http.StatusOK || out["slug"] != "project-1" {
		t.Fatalf("a project made with no name: %d %v", code, out)
	}
	if b := f.board("project-1"); tabs(b) != "project-1" || b.Projects[0].Name != "project 1" || b.Projects[0].Dir != f.work {
		t.Fatalf("it is project N in the default folder: %+v", b.Projects)
	}
	_, out = f.post("/api/lanes", `{"slug":"project-1","op":"add","name":"Review"}`)
	review := jsonInt(int64(out["lane"].(map[string]any)["id"].(float64)))
	f.post("/api/columns", `{"slug":"project-1","columns":["lane:`+review+`","done"]}`)
	first := f.lookup("project-1")
	busy := f.started(first, "busy")

	code, out = project(`{"op":"create","name":" ER  Verifier ","dir":"` + f.work + `","model":"opus","like":"project-1"}`)
	if code != http.StatusOK || out["slug"] != "er-verifier" {
		t.Fatalf("create: %d %v", code, out)
	}
	b := f.board("er-verifier")
	if tabs(b) != "project-1 er-verifier" || b.Projects[1].Name != "ER Verifier" || b.Projects[1].Model != "opus" || len(b.Threads) != 0 {
		t.Fatalf("a new project is the last tab, with no cards: %+v", b)
	}
	if len(b.Lanes) != 1 || b.Lanes[0].Name != "Review" || jsonInt(b.Lanes[0].ID) == review || strings.Join(b.Columns, " ") != "lane:"+jsonInt(b.Lanes[0].ID)+" done draft working blocked" {
		t.Fatalf("it has the source project's columns in the same order, as its own: %+v %v", b.Lanes, b.Columns)
	}
	for body, want := range map[string]int{
		`{"op":"create","name":"x","dir":"/no/such/dir"}`:                         http.StatusConflict,
		`{"op":"create","name":"x","like":"nope"}`:                                http.StatusNotFound,
		`{"op":"create","name":"` + strings.Repeat("x", jobs.MaxNameLen+1) + `"}`: http.StatusBadRequest,
		`{"op":"dance"}`:                                                               http.StatusBadRequest,
		`{"op":"edit","slug":"nope","name":"x"}`:                                       http.StatusNotFound,
		`{"op":"edit","slug":"er-verifier","name":" "}`:                                http.StatusConflict,
		`{"op":"edit","slug":"er-verifier","color":"mauve"}`:                           http.StatusBadRequest,
		`{"op":"edit","slug":"er-verifier","label":"` + strings.Repeat("x", 41) + `"}`: http.StatusBadRequest,
		`{"op":"delete","slug":"er-verifier"}`:                                         http.StatusConflict,
		`{"op":"reopen","slug":"er-verifier"}`:                                         http.StatusConflict,
		`{"op":"reopen"}`:                                                              http.StatusConflict,
		`{"op":"close","slug":"nope"}`:                                                 http.StatusNotFound,
	} {
		if code, out := project(body); code != want {
			t.Fatalf("%s: %d %v, want %d", body, code, out, want)
		}
	}
	if code := f.call(http.MethodGet, "/api/project", "", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET project: %d", code)
	}

	code, out = project(`{"op":"edit","slug":"er-verifier","label":" Awaiting  review ","color":"blue"}`)
	if code != http.StatusOK || out["slug"] != "er-verifier" {
		t.Fatalf("edit: %d %v", code, out)
	}
	if p := f.board("er-verifier").Projects[1]; p.Label != "Awaiting review" || p.Color != "blue" || p.Name != "ER Verifier" || p.Model != "opus" {
		t.Fatalf("an edit changes what it names and leaves the rest: %+v", p)
	}
	code, out = project(`{"op":"edit","slug":"project-1","name":"Logan","model":"sonnet","label":""}`)
	if code != http.StatusOK || out["slug"] != "logan" {
		t.Fatalf("a rename answers the slug the project now has: %d %v", code, out)
	}
	f.waitFor("the session to follow the slug", func() bool {
		f.svc.Tmux.Invalidate()
		return strings.HasPrefix(f.reload(busy).Tmux, "drv-logan-") && f.svc.Tmux.HasSession(f.reload(busy).Tmux)
	})

	if code, out := project(`{"op":"order","order":["er-verifier","logan"]}`); code != http.StatusOK {
		t.Fatalf("order: %d %v", code, out)
	}
	if got := tabs(f.board("logan")); got != "er-verifier logan" {
		t.Fatalf("the tabs in the order given: %q", got)
	}

	os.WriteFile(busy.PiSession, []byte(sessionHeader+userTurn), 0o644)
	f.st.UpdateThreadFields(busy.ID, map[string]any{"state": "working"})
	f.st.AppendCard(first.ID, "working", busy.ID)
	f.says(busy, "working")
	waiting := f.stored(first, store.Thread{Name: "old", State: "done", FinishedAt: 5})
	before := shown(f.board("logan"))
	if code, out := project(`{"op":"close","slug":"logan"}`); code != http.StatusOK {
		t.Fatalf("close: %d %v", code, out)
	}
	session := f.reload(busy).Tmux
	f.waitFor("its pi to close", func() bool { f.svc.Tmux.Invalidate(); return !f.svc.Tmux.HasSession(session) })
	if b := f.board("logan"); tabs(b) != "er-verifier" || b.Project != "er-verifier" || b.Closed != 1 {
		t.Fatalf("a closed project is off the tab row: %+v", b)
	}
	if code, out := project(`{"op":"close","slug":"er-verifier"}`); code != http.StatusConflict {
		t.Fatalf("the last open project refuses to close: %d %v", code, out)
	}
	if code, out := f.post("/api/job/thread", `{"slug":"logan","op":"new","name":"late"}`); code != http.StatusConflict {
		t.Fatalf("a closed project takes no thread: %d %v", code, out)
	}
	os.Remove(busy.PiSession[:len(busy.PiSession)-len("session.jsonl")] + "argv")
	if code, out := project(`{"op":"reopen"}`); code != http.StatusOK || out["slug"] != "logan" {
		t.Fatalf("reopen the project closed last: %d %v", code, out)
	}
	f.waitFor("its pi to come back", func() bool { return f.read(busy, "argv") != "" })
	b = f.board("logan")
	if tabs(b) != "er-verifier logan" || shown(b) != before || b.Closed != 0 {
		t.Fatalf("reopened with the same cards in the same columns: %q %q", tabs(b), shown(b))
	}
	if c := cardsOf(b)[busy.ID]; c.State != "working" || !c.Live {
		t.Fatalf("the working thread's pi is running: %+v", c)
	}
	if c := cardsOf(b)[waiting.ID]; c.State != "done" || c.Live {
		t.Fatalf("a done thread stays done: %+v", c)
	}

	project(`{"op":"close","slug":"logan"}`)
	if code, out := project(`{"op":"reopen","slug":"logan"}`); code != http.StatusOK {
		t.Fatalf("reopen by name: %d %v", code, out)
	}
	project(`{"op":"close","slug":"logan"}`)
	root := f.svc.Cfg.FreshJobDir(first)
	if code, out := project(`{"op":"delete","slug":"logan"}`); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, out)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("its folder under the jobs dir goes: %v", err)
	}
	if b := f.board(""); b.Closed != 0 || tabs(b) != "er-verifier" {
		t.Fatalf("deleted: %+v", b)
	}
}
