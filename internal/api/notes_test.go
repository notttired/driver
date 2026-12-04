package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"driver/internal/jobs"
	"driver/internal/store"
)

func TestJobNotes(t *testing.T) {
	f := newFixture(t, false)
	svc := f.svc
	j := f.project("notes")
	jobDir := filepath.Dir(f.stored(j, store.Thread{Name: "notes", State: "blocked"}).PiSession)
	post := func(body string) (int, map[string]any) {
		t.Helper()
		return f.post("/api/job/notes", body)
	}
	get := func(query string) (int, map[string]any) {
		t.Helper()
		var out map[string]any
		return f.call(http.MethodGet, "/api/job/notes?"+query, "", &out), out
	}
	byDir := "job_dir=" + url.QueryEscape(jobDir)
	dirJSON, _ := json.Marshal(jobDir)

	if code, out := post(`{"slug":"notes","text":"mine\n"}`); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("replace by slug: %d %v", code, out)
	}
	if code, out := get("slug=notes"); code != http.StatusOK || out["text"] != "mine\n" {
		t.Fatalf("read by slug: %d %v", code, out)
	}
	if code, out := get(byDir); code != http.StatusOK || out["text"] != "mine\n" {
		t.Fatalf("pi reads them by its job dir: %d %v", code, out)
	}

	if code, out := post(`{"job_dir":` + string(dirJSON) + `,"op":"append","text":"from pi"}`); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("append: %d %v", code, out)
	}
	if _, out := get("slug=notes"); out["text"] != "mine\n\nfrom pi" {
		t.Fatalf("an append goes at the end after a blank line: %q", out["text"])
	}

	renamed := "renamed"
	if _, err := svc.EditProject(f.lookup("notes"), jobs.ProjectEdit{Name: &renamed}); err != nil {
		t.Fatal(err)
	}
	if code, out := post(`{"job_dir":` + string(dirJSON) + `,"op":"replace","text":"rewritten"}`); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("replace by job dir after a rename: %d %v", code, out)
	}
	if _, out := get("slug=renamed"); out["text"] != "rewritten" {
		t.Fatalf("after replace: %q", out["text"])
	}

	f.project("empty")
	if code, out := post(`{"slug":"empty","op":"append","text":"first"}`); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("append by slug: %d %v", code, out)
	}
	if _, out := get("slug=empty"); out["text"] != "first" {
		t.Fatalf("an append to empty notes is the text alone: %q", out["text"])
	}

	if code, out := post(`{"slug":"renamed","op":"append","text":"  \n"}`); code != http.StatusBadRequest || out["error"] != "nothing to add" {
		t.Fatalf("empty append: %d %v", code, out)
	}
	if code, out := post(`{"slug":"renamed","op":"sort","text":"x"}`); code != http.StatusBadRequest || out["error"] != "op must be replace or append" {
		t.Fatalf("unknown op: %d %v", code, out)
	}
	if code, out := post(`{"slug":"renamed","op":"append","text":"` + strings.Repeat("x", jobs.MaxNotesRunes) + `"}`); code != http.StatusConflict ||
		out["error"] != "notes exceed 64000 characters" {
		t.Fatalf("an append past the cap: %d %v", code, out)
	}
	if code, out := get("job_dir=" + url.QueryEscape(filepath.Join(svc.Cfg.JobsDir(), "gone-99"))); code != http.StatusNotFound || out["error"] != "no such project" {
		t.Fatalf("unknown job dir: %d %v", code, out)
	}
}
