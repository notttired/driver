package jobs

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"driver/internal/store"
	"driver/internal/util"
)

// SetLane parks t in a column of its project's own, at its end, or with 0
// returns it to the end of the column its state names.
func (s *Service) SetLane(j *store.Job, t *store.Thread, laneID int64) error {
	if t.Archived() {
		return Refuse("thread %q is archived", t.Name)
	}
	if laneID != 0 {
		if _, err := s.laneOf(j, laneID); err != nil {
			return err
		}
	}
	if t.LaneID == laneID {
		return nil
	}
	if err := s.Store.UpdateThreadFields(t.ID, map[string]any{"lane_id": laneID}); err != nil {
		return err
	}
	moved, err := s.Store.GetThread(t.ID)
	if err != nil {
		return err
	}
	_, err = s.Store.AppendCard(j.ID, BoardColumn(moved), moved.ID)
	return err
}

// Reorder saves a column's full intended order; cards the board no longer
// shows in the column are dropped silently.
func (s *Service) Reorder(j *store.Job, column string, ids []int64) error {
	if !IsColumn(column) {
		laneID, ok := store.ParseLaneColumn(column)
		if !ok {
			return Refuse("unknown column %q", util.OneLine(column, 24))
		}
		if _, err := s.laneOf(j, laneID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return Refuse("unknown column %q", column)
			}
			return err
		}
	}
	threads, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return err
	}
	shown := make(map[int64]bool, len(threads))
	for _, t := range threads {
		shown[t.ID] = !t.Archived() && BoardColumn(t) == column
	}
	kept := make([]int64, 0, len(ids))
	for _, id := range ids {
		if shown[id] {
			kept = append(kept, id)
		}
	}
	return s.Store.SetCardColumn(j.ID, column, kept)
}

// SetThreadColor sets or clears ("") a card's own colour.
func (s *Service) SetThreadColor(t *store.Thread, color string) error {
	if color != "" && !ValidColor(color) {
		return fmt.Errorf("unknown color %s: %w", util.OneLine(color, 24), ErrBadInput)
	}
	if t.Archived() {
		return Refuse("thread %q is archived", t.Name)
	}
	return s.Store.UpdateThreadFields(t.ID, map[string]any{"color": color})
}

func (s *Service) freeThreadName(j *store.Job) (string, error) {
	threads, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return "", err
	}
	taken := make(map[string]bool, len(threads))
	for _, t := range threads {
		taken[strings.ToLower(t.Name)] = true
	}
	for n := len(threads) + 1; ; n++ {
		if name := fmt.Sprintf("thread %d", n); !taken[name] {
			return name, nil
		}
	}
}

func (s *Service) threadName(j *store.Job, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return s.freeThreadName(j)
	}
	return CleanThreadName(name)
}

// ForkThread copies from as a new thread of j — its conversation up to its
// finished work, model and colour — with a pi of its own, and places the
// card after its source when they share a column.
func (s *Service) ForkThread(j *store.Job, from *store.Thread, name string) (*store.Thread, error) {
	if err := openProject(j); err != nil {
		return nil, err
	}
	name, err := s.threadName(j, name)
	if err != nil {
		return nil, err
	}
	state := "ready"
	if fi, err := os.Stat(from.PiSession); from.PiSession != "" && err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
		state = "blocked"
	}
	lane := from.LaneID
	if from.Archived() {
		lane = 0
	}
	t, err := s.addThread(j, &store.Thread{Name: name, Model: from.Model, Color: from.Color, State: state, LaneID: lane}, from, true)
	if err != nil {
		return nil, err
	}
	if err := s.placeAfter(j, from, t); err != nil {
		log.Printf("fork %s · %s → %s: board order: %v", j.Slug, from.Name, t.Name, err)
	}
	return t, nil
}

func (s *Service) placeAfter(j *store.Job, src, card *store.Thread) error {
	column := BoardColumn(card)
	if src.Archived() || BoardColumn(src) != column {
		_, err := s.Store.AppendCard(j.ID, column, card.ID)
		return err
	}
	threads, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return err
	}
	stored, err := s.Store.CardOrder(j.ID)
	if err != nil {
		return err
	}
	var members []int64
	for _, t := range threads {
		if t.ID != card.ID && !t.Archived() && BoardColumn(t) == column {
			members = append(members, t.ID)
		}
	}
	out := make([]int64, 0, len(members)+1)
	for _, id := range store.ApplyColumnOrder(members, stored[column]) {
		out = append(out, id)
		if id == src.ID {
			out = append(out, card.ID)
		}
	}
	return s.Store.SetCardColumn(j.ID, column, out)
}
