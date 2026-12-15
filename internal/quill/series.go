package quill

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type Series struct {
	ID      string    `json:"id"`
	Draft   string    `json:"draft"`
	Version int       `json:"version"`
	Cursor  time.Time `json:"cursor"`
	Active  bool      `json:"active"`
}

type Edition struct {
	Draft   string `json:"draft"`
	Version int    `json:"version"`
}

type EditionChange struct {
	ID       string  `json:"id"`
	Expected Edition `json:"expected"`
	Next     Edition `json:"next"`
}

// ChangeEdition affects slots materialized after this transaction. It leaves
// the cursor and every already queued action bound to their original values.
func (s *Store) ChangeEdition(ctx context.Context, account string, change EditionChange, now time.Time) (Series, error) {
	b := Series{ID: change.ID}
	if !ID(change.ID) || !ID(change.Expected.Draft) || !ID(change.Next.Draft) || change.Expected.Version < 1 || change.Next.Version < 1 {
		return b, invalid("series edition change requires an ID and two valid draft versions")
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, account, true)
		if err != nil {
			return err
		}
		b, err = getSeries(ctx, tx, account, change.ID)
		if err != nil {
			return err
		}
		current := Edition{Draft: b.Draft, Version: b.Version}
		if current == change.Next {
			return nil
		}
		if current != change.Expected {
			return conflict("series edition changed. Refresh and try again")
		}
		d, err := getDraft(ctx, tx, account, change.Next.Draft, change.Next.Version)
		if err != nil {
			return err
		}
		if d.Kind != "series" || d.Language != a.Policy.Language || a.Policy.CheckCopy(d.Parts) != nil {
			return invalid("new edition requires a series draft that complies with the current copy policy")
		}
		var approvedLatest bool
		err = tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM approvals WHERE account=$1 AND draft=$2 AND version=$3 AND at <= $4)
			AND NOT EXISTS (SELECT 1 FROM drafts WHERE account=$1 AND id=$2 AND version>$3)`,
			account, d.ID, d.Version, now).Scan(&approvedLatest)
		if err != nil {
			return err
		}
		if !approvedLatest {
			return conflict("approve the latest version before using it as the next series edition")
		}
		if _, err = tx.Exec(ctx, "UPDATE series SET draft=$3,version=$4 WHERE account=$1 AND id=$2", account, b.ID, d.ID, d.Version); err != nil {
			return err
		}
		b.Draft, b.Version = d.ID, d.Version
		return record(ctx, tx, account, "", now, "series_edition_changed", change)
	})
	return b, err
}

func (s *Store) AddSeries(ctx context.Context, account string, b Series, now time.Time) error {
	if !ID(b.ID) || !ID(b.Draft) || b.Version < 1 || b.Cursor.Year() < 2000 || b.Cursor.Year() > 2100 {
		return invalid("invalid series")
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, account, true); err != nil {
			return err
		}
		d, err := getDraft(ctx, tx, account, b.Draft, b.Version)
		if err != nil {
			return err
		}
		if d.Kind != "series" {
			return invalid("recurring series requires a series draft")
		}
		b.Active = true
		tag, err := tx.Exec(ctx, "INSERT INTO series VALUES($1,$2,$3,$4,$5,true) ON CONFLICT DO NOTHING", account, b.ID, b.Draft, b.Version, b.Cursor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return conflict("series already exists")
		}
		return record(ctx, tx, account, "", now, "series_added", b)
	})
}
func (s *Store) SetSeries(ctx context.Context, account, id string, active bool, now time.Time) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, account, true); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE series SET active=$3 WHERE account=$1 AND id=$2", account, id, active)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return missing("series")
		}
		return record(ctx, tx, account, "", now, "series_status", map[string]any{"id": id, "active": active})
	})
}
func (s *Store) SeriesList(ctx context.Context, account string) ([]Series, error) {
	rows, err := s.db.Query(ctx, "SELECT id,draft,version,cursor_at,active FROM series WHERE account=$1 ORDER BY id LIMIT 300", account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Series, error) {
		var b Series
		err := row.Scan(&b.ID, &b.Draft, &b.Version, &b.Cursor, &b.Active)
		return b, err
	})
}

func getSeries(ctx context.Context, q queryOne, account, id string) (Series, error) {
	b := Series{ID: id}
	err := q.QueryRow(ctx, "SELECT draft,version,cursor_at,active FROM series WHERE account=$1 AND id=$2", account, id).
		Scan(&b.Draft, &b.Version, &b.Cursor, &b.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		err = missing("series")
	}
	return b, err
}

func (s *Store) AdvanceSeries(ctx context.Context, account, id string, now time.Time) ([]Action, error) {
	actions := make([]Action, 0)
	err := s.tx(ctx, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, account, true)
		if err != nil {
			return err
		}
		b, err := getSeries(ctx, tx, account, id)
		if err != nil {
			return err
		}
		if !b.Active || !now.After(b.Cursor) {
			return nil
		}
		cursor := b.Cursor
		// Older work is outside the replay horizon. The timeline records the jump.
		if cutoff := now.AddDate(0, 0, -360); cursor.Before(cutoff) {
			cursor = cutoff
		}
		slots, err := Due(a.Policy.Calendar, cursor, now)
		if err != nil {
			return err
		}
		d, err := getDraft(ctx, tx, account, b.Draft, b.Version)
		if err != nil {
			return err
		}
		for _, slot := range slots {
			id := "series-" + Hash([]string{b.ID, slot.UTC.Format(time.RFC3339)})
			action, err := addAction(ctx, tx, account, Schedule{id, b.Draft, b.Version, slot.UTC}, d, now)
			if err != nil {
				return err
			}
			actions = append(actions, action)
		}
		if _, err = tx.Exec(ctx, "UPDATE series SET cursor_at=$3 WHERE account=$1 AND id=$2", account, b.ID, now); err != nil {
			return err
		}
		return record(ctx, tx, account, "", now, "series_advanced", map[string]any{"id": id, "from": b.Cursor, "scannedFrom": cursor, "slots": len(slots)})
	})
	return actions, err
}
