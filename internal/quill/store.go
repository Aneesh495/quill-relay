package quill

import (
	"context"
	_ "embed"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

//go:embed provider-schema.sql
var providerSchema string

type Store struct {
	db   *pgxpool.Pool
	sink *pgxpool.Pool
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, invalid("invalid PostgreSQL connection string")
	}
	cfg.MaxConns = 12
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "10000"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	external := cfg.Copy()
	external.MaxConns = 3
	sink, err := pgxpool.NewWithConfig(ctx, external)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{db: pool, sink: sink}, nil
}

func (s *Store) Close() { s.db.Close(); s.sink.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(527756137)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS quill_schema (version integer PRIMARY KEY)"); err != nil {
			return err
		}
		var version int
		if err := tx.QueryRow(ctx, "SELECT coalesce(max(version),0) FROM quill_schema").Scan(&version); err != nil {
			return err
		}
		migrations := []string{schema, providerSchema}
		if version < 0 || version > len(migrations) {
			return conflict("unsupported database schema %d", version)
		}
		for i := version; i < len(migrations); i++ {
			if _, err := tx.Exec(ctx, migrations[i]); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "INSERT INTO quill_schema VALUES ($1)", i+1); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) tx(ctx context.Context, work func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.db, work)
}

type queryOne interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func getAccount(ctx context.Context, q queryOne, id string, lock bool) (Account, error) {
	a := Account{ID: id}
	query := "SELECT revision, policy FROM accounts WHERE id=$1"
	if lock {
		query += " FOR UPDATE"
	}
	err := q.QueryRow(ctx, query, id).Scan(&a.Revision, &a.Policy)
	if errors.Is(err, pgx.ErrNoRows) {
		err = missing("account")
	}
	return a, err
}
func (s *Store) Account(ctx context.Context, id string) (Account, error) {
	return getAccount(ctx, s.db, id, false)
}

func record(ctx context.Context, tx pgx.Tx, account, action string, now time.Time, kind string, value any) error {
	_, err := tx.Exec(ctx, "INSERT INTO timeline(account,action,at,kind,detail) VALUES($1,$2,$3,$4,$5)", account, action, now.UTC(), kind, value)
	return err
}
func (s *Store) PutPolicy(ctx context.Context, id string, expected int, policy Policy, now time.Time) (Account, error) {
	a := Account{id, expected + 1, policy}
	if !ID(id) || expected < 0 {
		return a, invalid("invalid account or policy revision")
	}
	if err := policy.Validate(); err != nil {
		return a, err
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if expected == 0 {
			tag, err := tx.Exec(ctx, "INSERT INTO accounts VALUES($1,1,$2) ON CONFLICT DO NOTHING", id, policy)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return conflict("account already exists")
			}
		} else {
			tag, err := tx.Exec(ctx, "UPDATE accounts SET revision=revision+1,policy=$3 WHERE id=$1 AND revision=$2", id, expected, policy)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return conflict("policy revision changed")
			}
		}
		return record(ctx, tx, id, "", now, "policy", a)
	})
	return a, err
}

// The singleton lock is acquired before the account lock by workers.
func (s *Store) GlobalPause(ctx context.Context, account string, paused bool, now time.Time) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE provider_switch SET paused=$1", paused); err != nil {
			return err
		}
		return record(ctx, tx, account, "", now, "global_pause", map[string]bool{"paused": paused})
	})
}
func (s *Store) Paused(ctx context.Context) (bool, error) {
	var paused bool
	err := s.db.QueryRow(ctx, "SELECT paused FROM provider_switch").Scan(&paused)
	return paused, err
}

type Consent struct {
	Actor   string    `json:"actor"`
	Allowed bool      `json:"allowed"`
	At      time.Time `json:"at"`
}

func (s *Store) SetConsent(ctx context.Context, account string, consent Consent) error {
	if !ID(consent.Actor) || consent.At.IsZero() {
		return invalid("invalid consent")
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, account, true); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO consent VALUES($1,$2,$3,$4)
			ON CONFLICT(account,actor) DO UPDATE SET allowed=excluded.allowed, at=excluded.at
			WHERE excluded.at > consent.at OR (excluded.at = consent.at AND NOT excluded.allowed AND consent.allowed)`,
			account, consent.Actor, consent.Allowed, consent.At)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return record(ctx, tx, account, "", consent.At, "consent", consent)
	})
}

type Interaction struct {
	ID      string    `json:"id"`
	Actor   string    `json:"actor"`
	Invited bool      `json:"invited"`
	At      time.Time `json:"at"`
}

func (s *Store) IngestInteraction(ctx context.Context, account string, incoming Interaction) (bool, error) {
	if !ID(incoming.ID) || !ID(incoming.Actor) || incoming.At.IsZero() {
		return false, invalid("invalid interaction")
	}
	inserted := false
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, account, true); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "INSERT INTO interactions VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", account, incoming.ID, incoming.Actor, incoming.Invited, incoming.At)
		if err != nil {
			return err
		}
		inserted = tag.RowsAffected() != 0
		if !inserted {
			var existing Interaction
			existing.ID = incoming.ID
			err := tx.QueryRow(ctx, "SELECT actor,invited,at FROM interactions WHERE account=$1 AND id=$2", account, incoming.ID).Scan(&existing.Actor, &existing.Invited, &existing.At)
			if err != nil {
				return err
			}
			if existing.Actor != incoming.Actor || existing.Invited != incoming.Invited || !existing.At.Equal(incoming.At.Truncate(time.Microsecond)) {
				return conflict("interaction ID was reused with new data")
			}
			return nil
		}
		return record(ctx, tx, account, "", incoming.At, "interaction", incoming)
	})
	return inserted, err
}

func (s *Store) Timeline(ctx context.Context, account string, after int64, limit int) ([]Event, error) {
	if after < 0 || limit < 1 || limit > 5000 {
		return nil, invalid("invalid timeline page")
	}
	rows, err := s.db.Query(ctx, "SELECT sequence,action,at,kind,detail FROM timeline WHERE account=$1 AND sequence>$2 ORDER BY sequence LIMIT $3", account, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Event, error) {
		var event Event
		err := row.Scan(&event.Sequence, &event.Action, &event.At, &event.Kind, &event.Data)
		return event, err
	})
}

func (s *Store) ServerVersion(ctx context.Context) (string, error) {
	var version string
	err := s.db.QueryRow(ctx, "SHOW server_version").Scan(&version)
	return version, err
}
