package jobs

import (
	"path/filepath"

	"driver/internal/pi"
	"driver/internal/store"
)

// startingGrace is how long a freshly launched pi may go without a
// status.json before its thread reads as blocked ("silent").
const startingGrace = 120

// PiInfo is the board's `pi` object: pi's state as the daemon last read it,
// and — when the derivation calls the job blocked — the reason, in the same
// vocabulary (idle | dialog | aborted | exited | silent). "ready" is pi open
// at its prompt with nothing sent yet (a draft that has its pane).
type PiInfo struct {
	State  string `json:"state"` // starting|ready|working|idle|dialog|aborted|exited|silent
	Tool   string `json:"tool,omitempty"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
	TS     int64  `json:"ts"`
}

// Observation is one derivation: the state the thread SHOULD be in now and
// pi's reading behind it.
type Observation struct {
	State string
	Pi    *PiInfo
}

// ObserveThread derives a thread's state (docs/DESIGN.md "State
// derivation") from its stored state (ready, working or blocked: the column
// a pi that has not reported yet keeps), its pi's tmux liveness, its
// status.json and the clock. It is pure, so the tick and the board share it.
func ObserveThread(stored string, startedAt int64, live bool, st *pi.Status, now int64) Observation {
	if !live {
		ts := startedAt
		if st != nil && st.TS > ts {
			ts = st.TS
		}
		return Observation{State: "blocked", Pi: &PiInfo{State: "exited", Reason: "exited", TS: ts}}
	}
	if st == nil {
		if now-startedAt < startingGrace {
			// a just-opened pi keeps its column (ready stays in DRAFT, a
			// fork in BLOCKED) while it boots and the extension writes its
			// first status
			state := "working"
			if stored == "ready" || stored == "blocked" {
				state = stored
			}
			return Observation{State: state, Pi: &PiInfo{State: "starting", TS: startedAt}}
		}
		return Observation{State: "blocked", Pi: &PiInfo{State: "silent", Reason: "silent", TS: startedAt}}
	}
	info := &PiInfo{State: st.State, Tool: st.Tool, TS: st.TS}
	switch st.State {
	case "ready":
		return Observation{State: "ready", Pi: info}
	case "working":
		return Observation{State: "working", Pi: info}
	}
	// idle, dialog, aborted, exited (pi shutting down inside a live pane) and
	// anything unknown all need the operator
	info.Reason = st.State
	return Observation{State: "blocked", Pi: info}
}

// holdBlocked confirms a working thread's blocked reading over two consecutive
// ticks before the daemon acts on it (kraken's one-tick hold: it hides any
// one-tick misread, and the idle a resumed session reports at session_start
// before its operator has typed). It returns the state to act on and the tick to
// remember as the hold's start (0 = no hold in progress). The hold demands
// ADJACENCY: a stale entry from an earlier, interrupted hold never confirms
// a fresh reading. Only the working → blocked edge is held; every other
// transition passes through.
func holdBlocked(persisted, derived string, firstTick, tickN int) (string, int) {
	if derived != "blocked" || persisted != "working" {
		return derived, 0
	}
	if firstTick == 0 || tickN-firstTick != 1 {
		return "working", tickN
	}
	return "blocked", firstTick
}

// ReadThreadStatus reads a thread's status.json.
func (c Config) ReadThreadStatus(j *store.Job, t *store.Thread) *pi.Status {
	return readStatus(c.ThreadDir(j, t))
}

func readStatus(dir string) *pi.Status {
	st, found, err := pi.ReadStatus(filepath.Join(dir, "status.json"))
	if err != nil || !found {
		return nil
	}
	return &st
}

type RetryPlan string

const (
	RetryNone     RetryPlan = ""
	RetryContinue RetryPlan = "continue"
	RetryRestart  RetryPlan = "restart"
	RetryResume   RetryPlan = "resume"
)

// PlanThreadRetry reports whether RETRY has something to do for a thread
// known to be waiting.
func PlanThreadRetry(live bool, st *pi.Status, conv pi.Conversation) bool {
	return planRetry(live, st, conv) != RetryNone
}

// planRetry is what RETRY would do for a pi known to be waiting.
func planRetry(live bool, st *pi.Status, conv pi.Conversation) RetryPlan {
	_, failed := conv.Failed()
	if !live {
		if failed || conv.Pending {
			return RetryResume
		}
		return RetryRestart
	}
	if st != nil && st.State == "idle" && failed {
		return RetryContinue
	}
	return RetryNone
}
