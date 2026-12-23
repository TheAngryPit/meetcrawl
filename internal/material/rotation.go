package material

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"sort"
)

// The cursor only changes visit order. It never certifies a download or excludes a recording.
func VisitRecordings[T any](c *Capture, rows []T, id func(T) string, visit func(T) error) error {
	if len(rows) == 0 {
		return nil
	}
	if _, err := c.db.ExecContext(c.ctx, "create table if not exists file_rotation (slot integer primary key check(slot=1), attempted blob not null)"); err != nil {
		return err
	}
	var previous []byte
	err := c.db.QueryRowContext(c.ctx, "select attempted from file_rotation where slot=1").Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && len(previous) != sha256.Size {
		return errors.New("invalid file scan cursor")
	}
	sort.Slice(rows, func(i, j int) bool { return id(rows[i]) < id(rows[j]) })
	start := 0
	for i, row := range rows {
		digest := sha256.Sum256([]byte(id(row)))
		if string(digest[:]) == string(previous) {
			start = i + 1
			break
		}
	}
	for i := range rows {
		row := rows[(start+i)%len(rows)]
		digest := sha256.Sum256([]byte(id(row)))
		if _, err := c.db.ExecContext(c.ctx, "insert or replace into file_rotation(slot, attempted) values(1,?)", digest[:]); err != nil {
			return err
		}
		if err := visit(row); err != nil {
			return err
		}
	}
	return c.ctx.Err()
}
