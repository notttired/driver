package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"driver/internal/pi"
	"driver/internal/store"
	"driver/internal/util"
)

type ProjectEdit struct {
	Name, Label, Color, Model *string
}

func (s *Service) allProjects() ([]*store.Job, error) {
	all, err := s.Store.ListJobs()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(all, func(i, k int) bool {
		if all[i].Position != all[k].Position {
			return all[i].Position < all[k].Position
		}
		return all[i].ID < all[k].ID
	})
	return all, nil
}

func (s *Service) Projects() ([]*store.Job, error) {
	all, err := s.allProjects()
	if err != nil {
		return nil, err
	}
	open := make([]*store.Job, 0, len(all))
	for _, j := range all {
		if !j.Closed() {
			open = append(open, j)
		}
	}
	return open, nil
}

func freeSlug(name string, taken []*store.Job, self int64) string {
	base := Slugify(name)
	if base == "" {
		base = "project"
	}
	held := map[string]bool{}
	for _, j := range taken {
		if j.ID != self {
			held[j.Slug] = true
		}
	}
	slug := base
	for n := 2; held[slug]; n++ {
		suffix := fmt.Sprintf("-%d", n)
		slug = strings.TrimRight(base[:min(len(base), 64-len(suffix))], "-") + suffix
	}
	return slug
}

func freeProjectName(taken []*store.Job) string {
	held := map[string]bool{}
	for _, j := range taken {
		held[strings.ToLower(j.DisplayName())] = true
		held[j.Slug] = true
	}
	for n := len(taken) + 1; ; n++ {
		name := fmt.Sprintf("project %d", n)
		if !held[name] && !held[Slugify(name)] {
			return name
		}
	}
}

func (s *Service) CreateProject(name, dir, model string, like *store.Job) (*store.Job, error) {
	name, err := CleanName(name)
	if err != nil {
		return nil, err
	}
	all, err := s.Store.ListJobs()
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = freeProjectName(all)
	}
	dir = util.ExpandTilde(strings.TrimSpace(dir))
	if dir == "" {
		dir = s.Cfg.DefaultDir
	}
	if !util.IsDir(dir) {
		return nil, Refuse("dir %q is not an existing directory", dir)
	}
	j := &store.Job{Slug: freeSlug(name, all, 0), Name: name, Dir: dir, Model: strings.TrimSpace(model)}
	if _, err := s.Store.CreateJob(j); err != nil {
		return nil, mapStoreErr(err)
	}
	if like != nil {
		if err := s.copyColumns(like, j); err != nil {
			log.Printf("project %s: columns of %s not copied: %v", j.Slug, like.Slug, err)
		}
	}
	return j, nil
}

func (s *Service) copyColumns(from, to *store.Job) error {
	lanes, err := s.Store.ListLanesOf(from.ID)
	if err != nil {
		return err
	}
	copies := map[string]string{}
	for _, l := range lanes {
		c, err := s.Store.AddLaneTo(to.ID, l.Name)
		if err != nil {
			return err
		}
		copies[store.LaneColumn(l.ID)] = store.LaneColumn(c.ID)
	}
	saved, ok, err := s.savedColumns(from)
	if err != nil || !ok {
		return err
	}
	own := make([]string, 0, len(saved))
	for _, c := range saved {
		if copied, ok := copies[c]; ok {
			c = copied
		}
		own = append(own, c)
	}
	return s.SetColumns(to, own)
}

func (s *Service) EditProject(j *store.Job, e ProjectEdit) (*store.Job, error) {
	fields := map[string]any{}
	slug := j.Slug
	if e.Name != nil {
		name, err := CleanName(*e.Name)
		if err != nil {
			return nil, err
		}
		if name == "" {
			return nil, Refuse("a project needs a name")
		}
		if name != j.Name {
			all, err := s.Store.ListJobs()
			if err != nil {
				return nil, err
			}
			fields["name"] = name
			if slug = freeSlug(name, all, j.ID); slug != j.Slug {
				fields["slug"] = slug
			}
		}
	}
	if e.Label != nil {
		label, err := CleanLabel(*e.Label)
		if err != nil {
			return nil, err
		}
		if label != j.Label {
			fields["label"] = label
		}
	}
	if e.Color != nil {
		color := strings.TrimSpace(*e.Color)
		if color != "" && !ValidColor(color) {
			return nil, fmt.Errorf("unknown color %s: %w", util.OneLine(color, 24), ErrBadInput)
		}
		if color != j.Color {
			fields["color"] = color
		}
	}
	if e.Model != nil {
		if model := strings.TrimSpace(*e.Model); model != j.Model {
			fields["model"] = model
		}
	}
	if len(fields) == 0 {
		return j, nil
	}
	if _, err := s.Store.UpdateJobFields(j.ID, j.Rev, fields); err != nil {
		return nil, mapStoreErr(err)
	}
	if slug != j.Slug {
		if err := s.renameThreadSessions(j, &store.Job{ID: j.ID, Slug: slug}); err != nil {
			log.Printf("rename %s → %s: thread sessions: %v", j.Slug, slug, err)
		}
	}
	return s.Store.GetJobByID(j.ID)
}

func (s *Service) SetProjectOrder(slugs []string) error {
	open, err := s.Projects()
	if err != nil {
		return err
	}
	bySlug := make(map[string]*store.Job, len(open))
	for _, j := range open {
		bySlug[j.Slug] = j
	}
	placed := map[int64]bool{}
	order := make([]*store.Job, 0, len(open))
	for _, slug := range slugs {
		if j := bySlug[slug]; j != nil && !placed[j.ID] {
			placed[j.ID] = true
			order = append(order, j)
		}
	}
	for _, j := range open {
		if !placed[j.ID] {
			order = append(order, j)
		}
	}
	for i, j := range order {
		if j.Position == int64(i) {
			continue
		}
		if _, err := s.Store.UpdateJobFields(j.ID, j.Rev, map[string]any{"position": int64(i)}); err != nil {
			return mapStoreErr(err)
		}
	}
	return nil
}

func (s *Service) CloseProject(j *store.Job) error {
	if j.Closed() {
		return Refuse("project %s is already closed", j.Slug)
	}
	open, err := s.Projects()
	if err != nil {
		return err
	}
	if len(open) <= 1 {
		return Refuse("project %s is the last one open — it stays", j.Slug)
	}
	threads, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return err
	}
	if _, err := s.Store.UpdateJobFields(j.ID, j.Rev, map[string]any{"closed_at": time.Now().Unix()}); err != nil {
		return mapStoreErr(err)
	}
	for _, t := range threads {
		if !Live(t) {
			continue
		}
		if err := s.killSession(j, t); err != nil {
			log.Printf("close %s · %s: %v", j.Slug, t.Name, err)
		}
	}
	return nil
}

func (s *Service) LastClosed() (*store.Job, error) {
	all, err := s.Store.ListJobs()
	if err != nil {
		return nil, err
	}
	var last *store.Job
	for _, j := range all {
		if j.Closed() && (last == nil || j.ClosedAt > last.ClosedAt || (j.ClosedAt == last.ClosedAt && j.ID > last.ID)) {
			last = j
		}
	}
	if last == nil {
		return nil, Refuse("no project is closed")
	}
	return last, nil
}

func (s *Service) ReopenProject(j *store.Job) error {
	if !j.Closed() {
		return Refuse("project %s is open", j.Slug)
	}
	threads, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return err
	}
	for _, t := range threads {
		if !Live(t) {
			continue
		}
		if err := s.bringBack(j, t); err != nil {
			log.Printf("reopen %s · %s: not brought back: %v", j.Slug, t.Name, err)
		}
	}
	_, err = s.Store.UpdateJobFields(j.ID, j.Rev, map[string]any{"closed_at": int64(0)})
	return mapStoreErr(err)
}

func (s *Service) bringBack(j *store.Job, t *store.Thread) error {
	conv, err := pi.ReadConversation(t.PiSession)
	if err != nil {
		return err
	}
	return s.restartThread(j, t, t.State == "working" && conv.Pending)
}

func (s *Service) DeleteProject(j *store.Job) error {
	if !j.Closed() {
		return Refuse("project %s is open — close it first", j.Slug)
	}
	threads, err := s.Store.ListThreads(j.ID)
	if err != nil {
		return err
	}
	for _, t := range threads {
		if err := s.killSession(j, t); err != nil {
			return err
		}
	}
	dirs := s.jobRoots(j)
	if err := s.Store.DeleteJob(j.ID); err != nil {
		return err
	}
	for _, d := range dirs {
		if strings.HasPrefix(d, s.Cfg.JobsDir()+string(filepath.Separator)) {
			_ = os.RemoveAll(d)
		}
	}
	return nil
}

const columnsKey = "board-columns"

func columnsKeyOf(j *store.Job) string { return fmt.Sprintf("%s:%d", columnsKey, j.ID) }

func (s *Service) savedColumns(j *store.Job) ([]string, bool, error) {
	raw, err := s.Store.GetKV(columnsKeyOf(j))
	if errors.Is(err, store.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var saved []string
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		log.Printf("columns of %s: ignoring unreadable saved order: %v", j.Slug, err)
		return nil, false, nil
	}
	return saved, true, nil
}

// Columns is a project's column order: the saved order less what is gone,
// then every column it does not list — the state columns in their own order,
// its own columns by position.
func (s *Service) Columns(j *store.Job) ([]string, error) {
	lanes, err := s.Store.ListLanesOf(j.ID)
	if err != nil {
		return nil, err
	}
	saved, _, err := s.savedColumns(j)
	if err != nil {
		return nil, err
	}
	return orderColumns(saved, lanes), nil
}

// SetColumns saves a project's column order: unknown keys are dropped and
// columns left out go last.
func (s *Service) SetColumns(j *store.Job, keys []string) error {
	lanes, err := s.Store.ListLanesOf(j.ID)
	if err != nil {
		return err
	}
	return s.saveColumns(j, orderColumns(keys, lanes))
}

func (s *Service) saveColumns(j *store.Job, keys []string) error {
	raw, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	return s.Store.SetKV(columnsKeyOf(j), string(raw))
}

func orderColumns(keys []string, lanes []*store.Lane) []string {
	known := make(map[string]bool, len(Columns)+len(lanes))
	for _, c := range Columns {
		known[c] = true
	}
	for _, l := range lanes {
		known[store.LaneColumn(l.ID)] = true
	}
	out := make([]string, 0, len(known))
	seen := make(map[string]bool, len(known))
	for _, k := range keys {
		if known[k] && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, c := range Columns {
		if !seen[c] {
			out = append(out, c)
		}
	}
	for _, l := range lanes {
		if k := store.LaneColumn(l.ID); !seen[k] {
			out = append(out, k)
		}
	}
	return out
}

func (s *Service) laneOf(j *store.Job, id int64) (*store.Lane, error) {
	l, err := s.Store.GetLane(id)
	if err != nil {
		return nil, err
	}
	if l.JobID != j.ID {
		return nil, store.ErrNotFound
	}
	return l, nil
}

func (s *Service) AddLane(j *store.Job, name string) (*store.Lane, error) {
	name, err := CleanLaneName(name)
	if err != nil {
		return nil, err
	}
	return s.Store.AddLaneTo(j.ID, name)
}

func (s *Service) RenameLane(j *store.Job, id int64, name string) error {
	name, err := CleanLaneName(name)
	if err != nil {
		return err
	}
	if _, err := s.laneOf(j, id); err != nil {
		return err
	}
	return s.Store.RenameLane(id, name)
}

// DeleteLane removes the column; the cards it held go back to the end of
// the columns their states name.
func (s *Service) DeleteLane(j *store.Job, id int64) error {
	if _, err := s.laneOf(j, id); err != nil {
		return err
	}
	held, err := s.Store.DeleteLane(id)
	if err != nil {
		return err
	}
	for _, threadID := range held {
		t, err := s.Store.GetThread(threadID)
		if err != nil {
			return err
		}
		if t.Archived() {
			continue
		}
		if _, err := s.Store.AppendCard(j.ID, DisplayState(t), t.ID); err != nil {
			return err
		}
	}
	columns, err := s.Columns(j)
	if err != nil {
		return err
	}
	return s.saveColumns(j, columns)
}
