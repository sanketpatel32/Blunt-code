package database

import (
	"context"
	"time"
)

// PRWatch is one workspace's auto-poll setting (A1).
type PRWatch struct {
	WorkspaceID     string `json:"workspace_id"`
	Enabled         bool   `json:"enabled"`
	IntervalMinutes int    `json:"interval_minutes"`
}

func (d *DB) SavePRWatch(ctx context.Context, watch PRWatch) error {
	return retrySQLiteBusy(ctx, func() error {
		_, err := d.SQL.ExecContext(ctx, `INSERT INTO pr_watches(workspace_id,enabled,interval_minutes,updated_at) VALUES(?,?,?,?) ON CONFLICT(workspace_id) DO UPDATE SET enabled=excluded.enabled,interval_minutes=excluded.interval_minutes,updated_at=excluded.updated_at`,
			watch.WorkspaceID, watch.Enabled, watch.IntervalMinutes, dbTime(time.Now()))
		return err
	})
}

// EnabledPRWatches lists the workspaces that opted in to auto-poll.
func (d *DB) EnabledPRWatches(ctx context.Context) ([]PRWatch, error) {
	rows, err := d.SQL.QueryContext(ctx, `SELECT workspace_id,interval_minutes FROM pr_watches WHERE enabled=1 ORDER BY workspace_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PRWatch
	for rows.Next() {
		watch := PRWatch{Enabled: true}
		if err := rows.Scan(&watch.WorkspaceID, &watch.IntervalMinutes); err != nil {
			return nil, err
		}
		out = append(out, watch)
	}
	return out, rows.Err()
}
