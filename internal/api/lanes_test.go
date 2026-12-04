package api

import (
	"net/http"
	"strings"
	"testing"

	"driver/internal/jobs"
	"driver/internal/store"
)

func TestLanes(t *testing.T) {
	f := newFixture(t, false)
	j, other := f.project("Multi"), f.project("Other")
	alpha := f.stored(j, store.Thread{Name: "alpha", State: "working"})
	beta := f.stored(j, store.Thread{Name: "beta", State: "working"})
	gamma := f.stored(j, store.Thread{Name: "gamma", State: "blocked"})
	theirs := f.stored(other, store.Thread{Name: "theirs", State: "working"})
	for _, th := range []*store.Thread{alpha, beta} {
		f.st.AppendCard(j.ID, "working", th.ID)
	}
	lane := func(out map[string]any) string { return jsonInt(int64(out["lane"].(map[string]any)["id"].(float64))) }
	park := func(slug string, th *store.Thread, lane string) (int, map[string]any) {
		return f.post("/api/job/lane", `{"slug":"`+slug+`","thread":`+jsonInt(th.ID)+`,"lane":`+lane+`}`)
	}

	code, out := f.post("/api/lanes", `{"slug":"multi","op":"add","name":"  Awaiting   review "}`)
	if code != http.StatusOK || out["lane"].(map[string]any)["name"] != "Awaiting review" {
		t.Fatalf("add: %d %v", code, out)
	}
	review := lane(out)
	_, out = f.post("/api/lanes", `{"slug":"other","op":"add","name":"Theirs"}`)
	foreign := lane(out)
	if b := f.board("multi"); len(b.Lanes) != 1 || b.Lanes[0].Name != "Awaiting review" {
		t.Fatalf("a column added to one project: %+v", b.Lanes)
	}
	if b := f.board("other"); len(b.Lanes) != 1 || b.Lanes[0].Name != "Theirs" {
		t.Fatalf("is not on another: %+v", b.Lanes)
	}
	for _, bad := range []string{`{"slug":"multi","op":"add","name":" "}`, `{"slug":"multi","op":"add","name":"` + strings.Repeat("x", jobs.MaxLaneNameLen+1) + `"}`, `{"slug":"multi","op":"sort"}`} {
		if code, out := f.post("/api/lanes", bad); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %v", bad, code, out)
		}
	}
	if code, _ := f.post("/api/lanes", `{"slug":"nope","op":"add","name":"x"}`); code != http.StatusNotFound {
		t.Fatalf("a column on an unknown project: %d", code)
	}

	if code, out := park("multi", alpha, review); code != http.StatusOK {
		t.Fatalf("park: %d %v", code, out)
	}
	if code, out := park("multi", gamma, review); code != http.StatusOK {
		t.Fatalf("park: %d %v", code, out)
	}
	b := f.board("multi")
	if got := shown(b); got != "beta alpha gamma" {
		t.Fatalf("parked cards line up in the column in the order they came: %q", got)
	}
	if c := cardsOf(b)[alpha.ID]; c.State != "working" || jsonInt(c.Lane) != review {
		t.Fatalf("a parked card keeps its state: %+v", c)
	}
	if code, out := park("multi", alpha, foreign); code != http.StatusNotFound || out["error"] != "no such column" {
		t.Fatalf("another project's column: %d %v", code, out)
	}
	if code, out := park("multi", theirs, review); code != http.StatusNotFound || out["error"] != "no such thread" {
		t.Fatalf("another project's thread: %d %v", code, out)
	}
	if code, _ := park("multi", alpha, "0"); code != http.StatusOK {
		t.Fatalf("unpark: %d", code)
	}
	if got := shown(f.board("multi")); got != "beta alpha gamma" {
		t.Fatalf("unparked, a card is last in the column its state names: %q", got)
	}
	park("multi", alpha, review)

	col := "lane:" + review
	if code, out := f.post("/api/reorder", `{"slug":"multi","column":"`+col+`","threads":[`+jsonInt(alpha.ID)+`,`+jsonInt(gamma.ID)+`,`+jsonInt(beta.ID)+`]}`); code != http.StatusOK {
		t.Fatalf("reorder: %d %v", code, out)
	}
	if got := shown(f.board("multi")); got != "beta alpha gamma" {
		t.Fatalf("a column of your own takes the order given, less the cards it does not hold: %q", got)
	}
	if code, out := f.post("/api/reorder", `{"slug":"multi","column":"lane:`+foreign+`","threads":[]}`); code != http.StatusConflict {
		t.Fatalf("reordering another project's column: %d %v", code, out)
	}
	if code, out := f.post("/api/reorder", `{"slug":"nope","column":"draft","threads":[]}`); code != http.StatusNotFound {
		t.Fatalf("reordering on an unknown project: %d %v", code, out)
	}

	if code, out := f.post("/api/lanes", `{"slug":"multi","op":"rename","id":`+review+`,"name":"Review"}`); code != http.StatusOK {
		t.Fatalf("rename: %d %v", code, out)
	}
	if b := f.board("multi"); b.Lanes[0].Name != "Review" {
		t.Fatalf("renamed: %+v", b.Lanes)
	}
	for _, op := range []string{"rename", "remove"} {
		if code, out := f.post("/api/lanes", `{"slug":"multi","op":"`+op+`","id":`+foreign+`,"name":"x"}`); code != http.StatusNotFound || out["error"] != "no such column" {
			t.Fatalf("%s another project's column: %d %v", op, code, out)
		}
	}
	if code, out := f.post("/api/lanes", `{"slug":"multi","op":"remove","id":`+review+`}`); code != http.StatusOK {
		t.Fatalf("remove: %d %v", code, out)
	}
	b = f.board("multi")
	if len(b.Lanes) != 0 || shown(b) != "beta alpha gamma" || cardsOf(b)[alpha.ID].Lane != 0 {
		t.Fatalf("a removed column returns its cards to the columns their states name: %+v %q", b.Lanes, shown(b))
	}
}

func TestColumns(t *testing.T) {
	f := newFixture(t, false)
	f.project("Multi")
	f.project("Other")
	columns := func(slug string) string { return strings.Join(f.board(slug).Columns, " ") }
	add := func(name string) string {
		_, out := f.post("/api/lanes", `{"slug":"multi","op":"add","name":"`+name+`"}`)
		return jsonInt(int64(out["lane"].(map[string]any)["id"].(float64)))
	}

	if got := columns("multi"); got != "draft working blocked done" {
		t.Fatalf("fresh board: %q", got)
	}
	later, review := add("later"), add("review")
	if got := columns("multi"); got != "draft working blocked done lane:"+later+" lane:"+review {
		t.Fatalf("new columns go last: %q", got)
	}
	if code, out := f.post("/api/columns", `{"slug":"multi","columns":["lane:`+later+`","watching","draft","done","nope","lane:99","working"]}`); code != http.StatusOK {
		t.Fatalf("reorder columns: %d %v", code, out)
	}
	if got := columns("multi"); got != "lane:"+later+" draft done working blocked lane:"+review {
		t.Fatalf("reordered (unknown dropped, missing appended): %q", got)
	}
	if got := columns("other"); got != "draft working blocked done" {
		t.Fatalf("another project keeps its own order: %q", got)
	}
	someday := add("someday")
	if got := columns("multi"); got != "lane:"+later+" draft done working blocked lane:"+review+" lane:"+someday {
		t.Fatalf("a column added after a reorder goes last: %q", got)
	}
	if code, out := f.post("/api/lanes", `{"slug":"multi","op":"remove","id":`+later+`}`); code != http.StatusOK {
		t.Fatalf("remove: %d %v", code, out)
	}
	if got := columns("multi"); got != "draft done working blocked lane:"+review+" lane:"+someday {
		t.Fatalf("after remove: %q", got)
	}
	if code, out := f.post("/api/reorder", `{"slug":"multi","column":"watching","threads":[]}`); code != http.StatusConflict {
		t.Fatalf("WATCHING is not a column: %d %v", code, out)
	}
	if code, out := f.post("/api/columns", `{"slug":"multi","columns":"draft"}`); code != http.StatusBadRequest {
		t.Fatalf("bad body: %d %v", code, out)
	}
	if code, out := f.post("/api/columns", `{"slug":"nope","columns":["draft"]}`); code != http.StatusNotFound {
		t.Fatalf("an unknown project: %d %v", code, out)
	}
}

func TestCardColor(t *testing.T) {
	f := newFixture(t, false)
	j := f.project("Multi")
	th := f.stored(j, store.Thread{Name: "A", State: "blocked"})
	color := func(c string) (int, map[string]any) {
		return f.post("/api/job/color", `{"slug":"multi","thread":`+jsonInt(th.ID)+`,"color":"`+c+`"}`)
	}
	if code, out := color("red"); code != http.StatusOK || cardsOf(f.board("multi"))[th.ID].Color != "red" {
		t.Fatalf("a card's own colour: %d %v", code, out)
	}
	if code, out := color(""); code != http.StatusOK || cardsOf(f.board("multi"))[th.ID].Color != "" {
		t.Fatalf("cleared: %d %v", code, out)
	}
	if code, out := color("mauve"); code != http.StatusBadRequest {
		t.Fatalf("an unknown colour: %d %v", code, out)
	}
	if code, out := f.post("/api/job/color", `{"slug":"multi","color":"red"}`); code != http.StatusBadRequest {
		t.Fatalf("a colour needs a thread: %d %v", code, out)
	}
}

func TestDoneLeavesTheLane(t *testing.T) {
	f := newFixture(t, false)
	j := f.project("Multi")
	th := f.stored(j, store.Thread{Name: "parked", State: "blocked"})
	lane, err := f.svc.AddLane(j, "later")
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := f.post("/api/job/lane", `{"slug":"multi","thread":`+jsonInt(th.ID)+`,"lane":`+jsonInt(lane.ID)+`}`); code != http.StatusOK {
		t.Fatalf("park: %d", code)
	}
	if code, _ := f.post("/api/done", on("multi", th)); code != http.StatusOK {
		t.Fatalf("done: %d", code)
	}
	b := f.board("multi")
	if len(b.Threads) != 1 || b.Threads[0].State != "done" || b.Threads[0].Lane != 0 {
		t.Fatalf("after DONE: %+v", b.Threads)
	}
	order, _ := f.st.CardOrder(j.ID)
	if got := order["done"]; len(got) != 1 || got[0] != th.ID {
		t.Fatalf("done order %v", got)
	}
}
