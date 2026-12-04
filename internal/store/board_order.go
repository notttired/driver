package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
)

// GetBoardOrder returns every column's job-id order, keyed by column name and
// sorted by position within each column.
func (s *Store) GetBoardOrder() (map[string][]int64, error) {
	rows, err := s.db.Query(`SELECT "column", job_id FROM board_order ORDER BY "column", position`)
	if err != nil {
		return nil, fmt.Errorf("get board order: %w", err)
	}
	defer rows.Close()
	out := map[string][]int64{}
	for rows.Next() {
		var col string
		var id int64
		if err := rows.Scan(&col, &id); err != nil {
			return nil, fmt.Errorf("get board order: %w", err)
		}
		out[col] = append(out[col], id)
	}
	return out, rows.Err()
}

// SetBoardColumn atomically replaces one column's job-id order (the reorder
// primitive drag-and-drop drives). ids are deduplicated (first wins, zero
// skipped) and each surviving id is removed from every other column in the
// same transaction, so a job always lives in exactly one column.
func (s *Store) SetBoardColumn(column string, ids []int64) error {
	seen := make(map[int64]bool, len(ids))
	deduped := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		deduped = append(deduped, id)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("set board column %s: %w", column, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM board_order WHERE "column" = ?`, column); err != nil {
		return fmt.Errorf("set board column %s: %w", column, err)
	}
	for i, id := range deduped {
		if _, err := tx.Exec(`DELETE FROM board_order WHERE "column" != ? AND job_id = ?`, column, id); err != nil {
			return fmt.Errorf("set board column %s: %w", column, err)
		}
		if _, err := tx.Exec(`INSERT INTO board_order ("column", position, job_id) VALUES (?, ?, ?)`, column, i, id); err != nil {
			return fmt.Errorf("set board column %s: %w", column, err)
		}
	}
	return tx.Commit()
}

// AppendToColumn puts job id at the end of column's order — the arrival
// slot — unless the column already lists it (a drag placed it there), and
// takes it out of every other column's order, so WORKING and BLOCKED read in
// the order their cards arrived. It reports whether the id was appended.
func (s *Store) AppendToColumn(column string, id int64) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("append to column %s: %w", column, err)
	}
	defer tx.Rollback()
	var listed int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM board_order WHERE "column" = ? AND job_id = ?`, column, id).Scan(&listed); err != nil {
		return false, fmt.Errorf("append to column %s: %w", column, err)
	}
	if listed > 0 {
		return false, nil
	}
	var parked Job
	if err := tx.QueryRow(`SELECT lane_id FROM jobs WHERE id = ?`, id).Scan(&parked.LaneID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("append to column %s: %w", column, err)
	}
	if p := ParkedColumn(&parked); p != "" && column != p {
		return false, nil
	}
	if _, err := tx.Exec(`DELETE FROM board_order WHERE job_id = ?`, id); err != nil {
		return false, fmt.Errorf("append to column %s: %w", column, err)
	}
	if _, err := tx.Exec(`INSERT INTO board_order ("column", position, job_id)
		SELECT ?, COALESCE(MAX(position), -1) + 1, ? FROM board_order WHERE "column" = ?`, column, id, column); err != nil {
		return false, fmt.Errorf("append to column %s: %w", column, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("append to column %s: %w", column, err)
	}
	return true, nil
}

// ApplyColumnOrder orders members (the ids of the jobs whose display state
// is this column) by the stored order: ids the stored order does not list
// come first, in the order given (callers pass them alphabetically by slug),
// then the listed ones in stored order. Stored ids not in members are
// ignored — stale rows never add phantom cards.
func ApplyColumnOrder(members []int64, stored []int64) []int64 {
	position := make(map[int64]int, len(stored))
	for i, id := range stored {
		if _, ok := position[id]; !ok {
			position[id] = i
		}
	}
	var unlisted, listed []int64
	for _, m := range members {
		if _, ok := position[m]; ok {
			listed = append(listed, m)
		} else {
			unlisted = append(unlisted, m)
		}
	}
	sort.SliceStable(listed, func(i, k int) bool { return position[listed[i]] < position[listed[k]] })
	out := make([]int64, 0, len(members))
	out = append(out, unlisted...)
	return append(out, listed...)
}

func (s *Store) CardOrder(jobID int64) (map[string][]int64, error) {
	rows, err := s.db.Query(`SELECT "column", thread_id FROM card_order WHERE job_id = ? ORDER BY "column", position`, jobID)
	if err != nil {
		return nil, fmt.Errorf("card order of %d: %w", jobID, err)
	}
	defer rows.Close()
	out := map[string][]int64{}
	for rows.Next() {
		var col string
		var id int64
		if err := rows.Scan(&col, &id); err != nil {
			return nil, fmt.Errorf("card order of %d: %w", jobID, err)
		}
		out[col] = append(out[col], id)
	}
	return out, rows.Err()
}

func (s *Store) SetCardColumn(jobID int64, column string, ids []int64) error {
	seen := make(map[int64]bool, len(ids))
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("set card column %s: %w", column, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM card_order WHERE job_id = ? AND "column" = ?`, jobID, column); err != nil {
		return fmt.Errorf("set card column %s: %w", column, err)
	}
	position := 0
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		if _, err := tx.Exec(`DELETE FROM card_order WHERE thread_id = ?`, id); err != nil {
			return fmt.Errorf("set card column %s: %w", column, err)
		}
		if _, err := tx.Exec(`INSERT INTO card_order (job_id, "column", position, thread_id) VALUES (?, ?, ?, ?)`, jobID, column, position, id); err != nil {
			return fmt.Errorf("set card column %s: %w", column, err)
		}
		position++
	}
	return tx.Commit()
}

func (s *Store) AppendCard(jobID int64, column string, threadID int64) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("append card to %s: %w", column, err)
	}
	defer tx.Rollback()
	var listed int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM card_order WHERE job_id = ? AND "column" = ? AND thread_id = ?`, jobID, column, threadID).Scan(&listed); err != nil {
		return false, fmt.Errorf("append card to %s: %w", column, err)
	}
	if listed > 0 {
		return false, nil
	}
	var lane int64
	if err := tx.QueryRow(`SELECT lane_id FROM threads WHERE id = ?`, threadID).Scan(&lane); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("append card to %s: %w", column, err)
	}
	if lane != 0 && column != LaneColumn(lane) {
		return false, nil
	}
	if _, err := tx.Exec(`DELETE FROM card_order WHERE thread_id = ?`, threadID); err != nil {
		return false, fmt.Errorf("append card to %s: %w", column, err)
	}
	if _, err := tx.Exec(`INSERT INTO card_order (job_id, "column", position, thread_id)
		SELECT ?, ?, COALESCE(MAX(position), -1) + 1, ? FROM card_order WHERE job_id = ? AND "column" = ?`, jobID, column, threadID, jobID, column); err != nil {
		return false, fmt.Errorf("append card to %s: %w", column, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("append card to %s: %w", column, err)
	}
	return true, nil
}

func (s *Store) RemoveCard(jobID, threadID int64) error {
	if _, err := s.db.Exec(`DELETE FROM card_order WHERE job_id = ? AND thread_id = ?`, jobID, threadID); err != nil {
		return fmt.Errorf("remove card %d: %w", threadID, err)
	}
	return nil
}
