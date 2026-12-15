package quill

import (
	"context"
	"time"
)

type MixRow struct {
	Kind          string `json:"kind"`
	TargetPercent int    `json:"targetPercent"`
	Queued        int    `json:"queued"`
}

// UpcomingMix counts the scheduled queue in the same window as the preview.
// Replies and review-only intents do not belong to the editorial mix.
func (s *Store) UpcomingMix(ctx context.Context, a Account, after, through time.Time) ([]MixRow, error) {
	rows := []MixRow{
		{Kind: "evergreen", TargetPercent: a.Policy.Mix.Evergreen},
		{Kind: "alert", TargetPercent: a.Policy.Mix.Alert},
		{Kind: "series", TargetPercent: a.Policy.Mix.Series},
	}
	err := s.db.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE d.body->>'kind'='evergreen'),
		count(*) FILTER (WHERE d.body->>'kind'='alert'),
		count(*) FILTER (WHERE d.body->>'kind'='series')
		FROM outbox o JOIN drafts d ON (o.account,o.draft,o.version)=(d.account,d.id,d.version)
		WHERE o.account=$1 AND o.state='queued' AND o.due>$2 AND o.due<=$3`,
		a.ID, after, through).Scan(&rows[0].Queued, &rows[1].Queued, &rows[2].Queued)
	return rows, err
}
