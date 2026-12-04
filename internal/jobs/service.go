package jobs

import (
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"unicode/utf8"

	"driver/internal/store"
	"driver/internal/util"
)

// Service is the engine's handle: the store, the resolved config and the
// tmux wrapper. The API layer calls its methods; the Daemon ticks on it.
type Service struct {
	Store *store.Store
	Cfg   Config
	Tmux  *Tmux
}

// NewService wires a Service over an open store.
func NewService(st *store.Store, cfg Config) *Service {
	return &Service{Store: st, Cfg: cfg, Tmux: NewTmux()}
}

// Lookup resolves a project's slug; store.ErrNotFound when no project holds
// it.
func (s *Service) Lookup(slug string) (*store.Job, error) {
	return s.Store.GetJobBySlug(slug)
}

// mapStoreErr turns the store's concurrency sentinels into refusals.
func mapStoreErr(err error) error {
	switch {
	case errors.Is(err, store.ErrStaleRev):
		return Refuse("edited elsewhere — reload")
	case errors.Is(err, store.ErrSlugTaken):
		return Refuse("slug is taken")
	}
	return err
}

// resolveTools finds pi and tmux; both missing read as refusals.
func (s *Service) resolveTools() (piBin string, err error) {
	if !s.Tmux.Available() {
		return "", Refuse("tmux not found on PATH")
	}
	piBin, err = exec.LookPath(s.Cfg.PiBin)
	if err != nil {
		return "", Refuse("pi not found (%s): set DRIVER_PI or PATH in %s", s.Cfg.PiBin, util.EnvFilePath())
	}
	return piBin, nil
}

func (s *Service) Watch(j *store.Job, t *store.Thread) error {
	return s.ask(j, t, WatchPrompt)
}

func (s *Service) Review(j *store.Job, t *store.Thread) error {
	return s.ask(j, t, ReviewPrompt)
}

func (s *Service) ask(j *store.Job, t *store.Thread, prompt string) error {
	sess := ThreadSessionName(j, t)
	if !s.Tmux.Available() || !s.Tmux.HasSession(sess) || s.Tmux.PaneDead(sess) {
		return Refuse("thread %q has no live pane", t.Name)
	}
	if err := s.Tmux.Paste(sess, prompt); err != nil {
		return Refuse("%v", err)
	}
	return nil
}

// clearStaleSession kills a session left under a name the thread's stored
// state says should be free: a launch that failed half-way or a kill that did not
// stick. Only driver creates drv-* names, so nothing else lives there.
func (s *Service) clearStaleSession(sess string) error {
	if !s.Tmux.HasSession(sess) {
		return nil
	}
	log.Printf("%s: killing stale tmux session", sess)
	return s.Tmux.KillSession(sess)
}

// MaxNotesRunes caps the operator's notes.
const MaxNotesRunes = 64000

// SetNotes replaces the project's notes.
func (s *Service) SetNotes(j *store.Job, text string) error {
	if utf8.RuneCountInString(text) > MaxNotesRunes {
		return Refuse("notes exceed %d characters", MaxNotesRunes)
	}
	_, err := s.Store.UpdateJobFields(j.ID, j.Rev, map[string]any{"notes": text})
	return mapStoreErr(err)
}

// AppendNotes adds text at the end of the notes, after a blank line.
func (s *Service) AppendNotes(j *store.Job, text string) error {
	text = strings.Trim(text, "\n")
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("nothing to add: %w", ErrBadInput)
	}
	if strings.TrimSpace(j.Notes) == "" {
		return s.SetNotes(j, text)
	}
	return s.SetNotes(j, strings.TrimRight(j.Notes, "\n")+"\n\n"+text)
}

// LookupJobDir finds the project one of whose threads keeps its session
// files in dir: the DRIVER_JOB_DIR its pi was started with, which a rename
// leaves alone.
func (s *Service) LookupJobDir(dir string) (*store.Job, error) {
	j, _, err := s.LookupThreadDir(dir)
	return j, err
}
