// Package api serves the JSON routes in docs/API.md over the jobs engine:
// the board payload, the project and thread verbs, directory and model
// autocomplete, and the terminal websocket.
package api

import (
	"net/http"
	"time"

	"driver/internal/jobs"
)

// Contract is the wire contract version the SPA checks.
const Contract = 2

// API holds the handlers' dependencies; nothing here is global.
type API struct {
	Svc     *jobs.Service
	Daemon  *jobs.Daemon
	Version string
	models  *modelCache
	// the conversation record per thread, cached on its session file's stamp
	conversations *conversationCache
}

// New wires an API over the engine.
func New(svc *jobs.Service, d *jobs.Daemon, version string) *API {
	return &API{Svc: svc, Daemon: d, Version: version, models: newModelCache(svc.Cfg, 10*time.Minute), conversations: newConversationCache()}
}

// Register mounts every route on mux.
func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("/api/health", a.health)
	mux.HandleFunc("/api/board", a.board)
	mux.HandleFunc("/api/project", a.project)
	mux.HandleFunc("/api/queue", a.threadAction("start", a.Svc.StartThread))
	mux.HandleFunc("/api/stop", a.threadAction("stop", a.Svc.StopThread))
	mux.HandleFunc("/api/done", a.threadAction("done", a.Svc.DoneThread))
	mux.HandleFunc("/api/kill", a.threadAction("kill", a.Svc.KillThread))
	mux.HandleFunc("/api/reactivate", a.threadAction("reactivate", a.Svc.ReactivateThread))
	mux.HandleFunc("/api/retry", a.threadAction("retry", a.Svc.RetryThread))
	mux.HandleFunc("/api/archive", a.threadAction("archive", a.Svc.ArchiveThread))
	mux.HandleFunc("/api/unarchive", a.threadAction("unarchive", a.Svc.UnarchiveThread))
	mux.HandleFunc("/api/delete", a.threadAction("delete", a.Svc.DeleteThread))
	mux.HandleFunc("/api/review", a.threadAction("review", a.Svc.Review))
	mux.HandleFunc("/api/watch", a.threadAction("watch", a.Svc.Watch))
	mux.HandleFunc("/api/reorder", a.reorder)
	mux.HandleFunc("/api/lanes", a.lanes)
	mux.HandleFunc("/api/columns", a.columns)
	mux.HandleFunc("/api/job/lane", a.jobLane)
	mux.HandleFunc("/api/job/color", a.jobColor)
	mux.HandleFunc("/api/job/thread", a.jobThread)
	mux.HandleFunc("/api/job/threads", a.jobThreads)
	mux.HandleFunc("/api/job/threads/update", a.jobThreadsUpdate)
	mux.HandleFunc("/api/job/threads/history", a.jobThreadsHistory)
	mux.HandleFunc("/api/job/threads/rename", a.jobThreadsRename)
	mux.HandleFunc("/api/job/threads/work", a.jobThreadsWork)
	mux.HandleFunc("/api/notices", a.notices)
	mux.HandleFunc("/api/job/paste", a.jobPaste)
	mux.HandleFunc("/api/context/browser", a.browserContext)
	mux.HandleFunc("/api/settings", a.settings)
	mux.HandleFunc("/api/settings/probe", a.settingsProbe)
	mux.HandleFunc("/api/settings/open", a.settingsOpen)
	mux.HandleFunc("/api/job/seen", a.threadAction("seen", a.Svc.MarkSeen))
	mux.HandleFunc("/api/job/notes", a.jobNotes)
	mux.HandleFunc("/api/job/conversation", a.jobConversation)
	mux.HandleFunc("/api/job/open", a.action("open", func(j jobReq) error { return a.Svc.OpenEditor(j.job) }))
	mux.HandleFunc("/api/dirs", a.dirs)
	mux.HandleFunc("/api/models", a.modelsHandler)
	mux.HandleFunc("/api/term", a.term)
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pid": a.Daemon.Status().PID, "version": a.Version, "contract": Contract})
}
