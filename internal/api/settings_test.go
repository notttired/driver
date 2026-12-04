package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"driver/internal/jobs"
)

func TestPasteAndSettings(t *testing.T) {
	f := newFixture(t, true)
	call, home, userHome := f.call, f.home, f.svc.Cfg.UserHome
	os.MkdirAll(filepath.Join(userHome, "Desktop"), 0o755)
	j := f.project("p")
	th := f.started(j, "first")
	paste := func(thread int64, text string) int {
		return call("POST", "/api/job/paste", `{"slug":"p","thread":`+jsonInt(thread)+`,"text":"`+text+`"}`, nil)
	}

	if code := paste(th.ID, `from the board\n`); code != http.StatusOK {
		t.Fatalf("paste: %d", code)
	}
	f.waitFor("the paste to land", func() bool { return strings.Contains(f.read(th, "typed"), "from the board") })
	if code := paste(th.ID, "  "); code != http.StatusConflict {
		t.Fatalf("an empty paste: %d", code)
	}
	if code := paste(th.ID, strings.Repeat("x", 64001)); code != http.StatusBadRequest {
		t.Fatalf("a long paste: %d", code)
	}
	if code := paste(99, "x"); code != http.StatusNotFound {
		t.Fatalf("an unknown thread: %d", code)
	}
	if code := call("POST", "/api/job/paste", `{"slug":"p","text":"x"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("a paste needs a thread: %d", code)
	}
	if code := call("POST", "/api/job/paste", `{"slug":"nope","thread":1,"text":"x"}`, nil); code != http.StatusNotFound {
		t.Fatalf("an unknown project: %d", code)
	}
	f.post("/api/done", on("p", th))
	if code := paste(th.ID, "hi"); code != http.StatusConflict {
		t.Fatalf("paste into a thread with no pane: %d", code)
	}

	// the front tab of a browser that is not running
	if code := call("GET", "/api/context/browser", "", nil); code != http.StatusConflict {
		t.Fatalf("browser context without a browser: %d", code)
	}

	var settings struct {
		Version string `json:"version"`
		Binary  string `json:"binary"`
		Home    string `json:"home"`
		Browser string `json:"browser"`
	}
	if code := call("GET", "/api/settings", "", &settings); code != http.StatusOK || settings.Version != "test" || settings.Binary == "" || settings.Home != home || settings.Browser != "No Such Browser" {
		t.Fatalf("settings: %d %+v", code, settings)
	}
	var probe struct {
		Folders []jobs.FolderProbe `json:"folders"`
	}
	if code := call("POST", "/api/settings/probe", `{"what":"folders"}`, &probe); code != http.StatusOK || len(probe.Folders) != 3 || probe.Folders[0].State != "ok" || probe.Folders[1].State != "missing" {
		t.Fatalf("folders probe: %d %+v", code, probe)
	}
	var bp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if code := call("POST", "/api/settings/probe", `{"what":"browser"}`, &bp); code != http.StatusOK || bp.OK || !strings.Contains(bp.Error, "not running") {
		t.Fatalf("browser probe: %d %+v", code, bp)
	}
	if code := call("POST", "/api/settings/probe", `{"what":"weather"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown probe: %d", code)
	}
	if code := call("POST", "/api/settings/open", `{"pane":"nowhere"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown pane: %d", code)
	}
}
