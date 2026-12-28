package state

import (
	"database/sql"
	"errors"
)

// WasClean reports whether the last mate notify found nothing to do. Without an
// earlier run it is false.
func (d *DB) WasClean() (bool, error) {
	var dirty bool
	err := d.db.QueryRow(`SELECT dirty FROM notify_state`).Scan(&dirty)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && !dirty, err
}

// SetNotifyDirty records what a mate notify run found, for the next WasClean.
func (d *DB) SetNotifyDirty(dirty bool) error {
	_, err := d.db.Exec(`INSERT OR REPLACE INTO notify_state (id, dirty) VALUES (1, ?)`, dirty)
	return err
}
