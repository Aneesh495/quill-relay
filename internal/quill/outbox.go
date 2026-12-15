package quill

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Schedule struct {
	ID      string    `json:"id"`
	Draft   string    `json:"draft"`
	Version int       `json:"version"`
	Due     time.Time `json:"due"`
}

func (req Schedule) validate() error {
	if !ID(req.ID) || !ID(req.Draft) || req.Version < 1 || req.Due.Year() < 2000 || req.Due.Year() > 2100 {
		return invalid("schedule requires action ID, draft version and supported due time")
	}
	return nil
}

const actionFields = "id,draft,version,due,next_at,state,reason,attempts,delivery_key,receipt"

type scanner interface{ Scan(...any) error }

func scanAction(row scanner) (Action, error) {
	var a Action
	err := row.Scan(&a.ID, &a.Draft, &a.Version, &a.Due, &a.Next, &a.State, &a.Reason, &a.Attempts, &a.Key, &a.Receipt)
	return a, err
}

func addAction(ctx context.Context, tx pgx.Tx, account string, req Schedule, d Draft, now time.Time) (Action, error) {
	req.Due = req.Due.UTC().Truncate(time.Microsecond)
	key := Hash([]string{"quill/v1", account, req.ID, d.ID, fmt.Sprint(d.Version)})
	parts := make([]string, len(d.Parts))
	for i, part := range d.Parts {
		parts[i] = strings.ToLower(strings.Join(strings.Fields(part), " "))
	}
	var created bool
	tag, err := tx.Exec(ctx, `INSERT INTO outbox(account,id,draft,version,due,next_at,state,reason,delivery_key,content_key,interaction)
		VALUES($1,$2,$3,$4,$5,$5,'queued','scheduled',$6,$7,$8) ON CONFLICT(account,id) DO NOTHING`,
		account, req.ID, d.ID, d.Version, req.Due, key, Hash(parts), d.Interaction)
	if err != nil {
		return Action{}, err
	}
	created = tag.RowsAffected() > 0
	a, err := scanAction(tx.QueryRow(ctx, "SELECT "+actionFields+" FROM outbox WHERE account=$1 AND id=$2", account, req.ID))
	if err != nil {
		return a, err
	}
	if !created {
		if a.Key != key || !a.Due.Equal(req.Due) {
			return a, conflict("action ID was reused with new data")
		}
		return a, nil
	}
	return a, record(ctx, tx, account, req.ID, now, "scheduled", a)
}

func (s *Store) Schedule(ctx context.Context, account string, req Schedule, now time.Time) (Action, error) {
	if err := req.validate(); err != nil {
		return Action{}, err
	}
	var a Action
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, account, true); err != nil {
			return err
		}
		d, err := getDraft(ctx, tx, account, req.Draft, req.Version)
		if err != nil {
			return err
		}
		a, err = addAction(ctx, tx, account, req, d, now)
		return err
	})
	return a, err
}

func (s *Store) ChangeSchedule(ctx context.Context, account, id string, due *time.Time, now time.Time) error {
	if !ID(id) || due != nil && (due.Year() < 2000 || due.Year() > 2100) {
		return invalid("invalid action or due time")
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, account, true); err != nil {
			return err
		}
		var a Action
		var err error
		if due == nil {
			a, err = scanAction(tx.QueryRow(ctx, `UPDATE outbox SET state='cancelled',reason='cancelled',fence=fence+1
				WHERE account=$1 AND id=$2 AND state='queued' RETURNING `+actionFields, account, id))
		} else {
			a, err = scanAction(tx.QueryRow(ctx, `UPDATE outbox SET due=$3,next_at=$3,reason='rescheduled',fence=fence+1
				WHERE account=$1 AND id=$2 AND state='queued' RETURNING `+actionFields, account, id, due.UTC()))
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict("only queued actions can change schedule")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, account, id, now, a.Reason, a)
	})
}

func (s *Store) Actions(ctx context.Context, account, after string, limit int) ([]Action, error) {
	if limit < 1 || limit > 5000 {
		return nil, invalid("invalid action page")
	}
	rows, err := s.db.Query(ctx, "SELECT "+actionFields+" FROM outbox WHERE account=$1 AND id>$2 ORDER BY id LIMIT $3", account, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Action, error) { return scanAction(row) })
}

type Facts struct {
	Rule           string `json:"rule"`
	PolicyRevision int    `json:"policyRevision"`
	DraftHash      string `json:"draftHash"`
	Kind           string `json:"kind"`
	Provider       string `json:"provider"`
	Disabled       bool   `json:"disabled"`
	Paused         bool   `json:"paused"`
	Approved       bool   `json:"approved"`
	Latest         bool   `json:"latest"`
	LanguageOK     bool   `json:"languageOK"`
	CopyIssue      string `json:"copyIssue,omitempty"`
	Quiet          bool   `json:"quiet"`
	Capped         bool   `json:"capped"`
	Trend          bool   `json:"trend"`
	Discovery      bool   `json:"discovery"`
	CitationOK     bool   `json:"citationOK"`
	Invited        bool   `json:"invited"`
	Consented      bool   `json:"consented"`
	Replies        bool   `json:"replies"`
	AI             bool   `json:"ai"`
	DuplicateBody  bool   `json:"duplicateBody"`
	DuplicateReply bool   `json:"duplicateReply"`
}

func Decide(f Facts) string {
	switch {
	case f.Trend || f.Kind == "trend":
		return "trend_review_only"
	case f.Discovery || f.Kind == "discovery":
		return "manual_reply_only"
	case f.Kind == "reply" && f.AI:
		return "written_x_approval_missing"
	case f.Kind == "reply" && (!f.Invited || !f.Replies):
		return "reply_ineligible"
	case f.Kind == "reply" && !f.Consented:
		return "opt_in_required_or_revoked"
	case f.Kind == "reply" && f.DuplicateReply:
		return "interaction_already_answered"
	case f.Disabled:
		return "provider_disabled"
	case f.Paused:
		return "publisher_paused"
	case !f.Approved:
		return "approval_required"
	case !f.Latest:
		return "superseded_draft"
	case !f.LanguageOK:
		return "language_policy_changed"
	case f.CopyIssue != "":
		return f.CopyIssue
	case !f.CitationOK:
		return "citation_stale_or_unapproved"
	case f.Quiet:
		return "quiet_hours"
	case f.Capped:
		return "account_daily_cap"
	case f.DuplicateBody:
		return "duplicate_publication"
	default:
		return "allow"
	}
}

func gather(ctx context.Context, tx pgx.Tx, account Account, a Action, d Draft, mode string, paused bool, now time.Time) (Facts, error) {
	f := Facts{Rule: RuleSet, PolicyRevision: account.Revision, DraftHash: Hash(d), Kind: d.Kind, Provider: mode, Disabled: mode != "sandbox",
		Paused: paused || account.Policy.Paused, LanguageOK: d.Language == account.Policy.Language, CitationOK: true, Replies: account.Policy.Replies, AI: d.AI}
	if issue := account.Policy.CheckCopy(d.Parts); issue != nil {
		f.CopyIssue = issue.Code
	}
	p, err := compileCalendar(account.Policy.Calendar)
	if err != nil {
		return f, err
	}
	here := now.In(p.loc)
	f.Quiet = p.isQuiet(here.Hour()*60 + here.Minute())
	err = tx.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM approvals WHERE account=$1 AND draft=$2 AND version=$3 AND at <= $7),
		NOT EXISTS(SELECT 1 FROM drafts WHERE account=$1 AND id=$2 AND version>$3),
		EXISTS(SELECT 1 FROM outbox a JOIN outbox b ON a.account=b.account AND a.content_key=b.content_key
		    WHERE a.account=$1 AND a.id=$4 AND b.id<>$4 AND b.state IN ('sent','unknown')),
		EXISTS(SELECT 1 FROM outbox WHERE account=$1 AND interaction=$5 AND id<>$4 AND state IN ('sent','unknown') AND $5<>''),
		(SELECT count(*) FROM outbox
		    WHERE account=$1 AND id<>$4 AND state IN ('sent','unknown') AND attempt_at BETWEEN $7 - interval '30 hours' AND $7 + interval '30 hours'
		    AND (attempt_at AT TIME ZONE $6)::date=($7 AT TIME ZONE $6)::date) >= $8`,
		account.ID, d.ID, d.Version, a.ID, d.Interaction, account.Policy.Calendar.Zone, now, account.Policy.DailyCap).
		Scan(&f.Approved, &f.Latest, &f.DuplicateBody, &f.DuplicateReply, &f.Capped)
	if err != nil {
		return f, err
	}
	if d.Interaction != "" {
		err = tx.QueryRow(ctx, `SELECT i.invited AND i.at <= $3,coalesce(c.allowed AND c.at <= $3,false)
			FROM interactions i LEFT JOIN consent c ON c.account=i.account AND c.actor=i.actor
			WHERE i.account=$1 AND i.id=$2`, account.ID, d.Interaction, now).Scan(&f.Invited, &f.Consented)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return f, err
		}
	}
	for _, digest := range d.Citations {
		var snap Snapshot
		err = tx.QueryRow(ctx, "SELECT snapshot FROM sources WHERE account=$1 AND digest=$2", account.ID, digest).Scan(&snap)
		if err != nil {
			return f, err
		}
		rule, ok := allowed(account.Policy, snap.ID)
		f.CitationOK = f.CitationOK && ok && rule.License == snap.License && !snap.Captured.After(now) &&
			now.Sub(snap.Published) <= time.Duration(account.Policy.FreshHours)*time.Hour
		f.Trend = f.Trend || snap.Kind == "trend"
		f.Discovery = f.Discovery || snap.Kind == "discovery"
	}
	return f, nil
}

type ProviderReceipt struct {
	Key       string    `json:"key"`
	Account   string    `json:"account"`
	ID        string    `json:"id"`
	BodyHash  string    `json:"bodyHash"`
	At        time.Time `json:"at"`
	Simulated bool      `json:"simulated"`
}
type Fault string

const (
	FaultAckLost   Fault = "ack_lost"
	FaultRateLimit Fault = "rate_limit"
	FaultTransport Fault = "transport"
)

type Worker struct {
	Store *Store
	Mode  string
	Fault func(Action) Fault
}
type Claim struct {
	Action Action
	Fence  int64
}
type DecisionReceipt struct {
	Facts   Facts  `json:"facts"`
	Outcome string `json:"outcome"`
	Digest  string `json:"digest"`
}

func logDecision(ctx context.Context, tx pgx.Tx, account, id string, now time.Time, f Facts, decision string) error {
	receipt := DecisionReceipt{Facts: f, Outcome: decision}
	receipt.Digest = Hash(receipt)
	return record(ctx, tx, account, id, now, "decision", receipt)
}

func (w Worker) lock(ctx context.Context, tx pgx.Tx, account string) (Account, bool, error) {
	var paused bool
	err := tx.QueryRow(ctx, "SELECT paused FROM provider_switch FOR SHARE").Scan(&paused)
	if err != nil {
		return Account{}, false, err
	}
	a, err := getAccount(ctx, tx, account, true)
	return a, paused, err
}
func transition(ctx context.Context, tx pgx.Tx, account string, a Action, now time.Time, state, reason string, next time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE outbox SET state=$3,reason=$4,next_at=$5,fence=fence+1,
		attempt_at=CASE WHEN $3='queued' THEN NULL ELSE attempt_at END WHERE account=$1 AND id=$2`, account, a.ID, state, reason, next)
	if err != nil {
		return err
	}
	return record(ctx, tx, account, a.ID, now, reason, map[string]any{"state": state, "key": a.Key, "attempts": a.Attempts})
}
func (w Worker) Reserve(ctx context.Context, account string, now time.Time) (Claim, bool, error) {
	var claim Claim
	found := false
	err := w.Store.tx(ctx, func(tx pgx.Tx) error {
		a, paused, err := w.lock(ctx, tx, account)
		if err != nil {
			return err
		}
		row := tx.QueryRow(ctx, "SELECT "+actionFields+` FROM outbox
			WHERE account=$1 AND state IN ('queued','unknown') AND next_at<=$2 ORDER BY next_at,id LIMIT 1`, account, now)
		act, err := scanAction(row)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		if act.State == "unknown" {
			return w.reconcile(ctx, tx, account, act, now)
		}
		d, err := getDraft(ctx, tx, account, act.Draft, act.Version)
		if err != nil {
			return err
		}
		f, err := gather(ctx, tx, a, act, d, w.Mode, paused, now)
		if err != nil {
			return err
		}
		decision := Decide(f)
		if decision != "allow" {
			if err = logDecision(ctx, tx, account, act.ID, now, f, decision); err != nil {
				return err
			}
			return transition(ctx, tx, account, act, now, "held", decision, now)
		}
		err = tx.QueryRow(ctx, `UPDATE outbox SET state='unknown',reason='reserved',next_at=$3,fence=fence+1,attempt_at=$4
			WHERE account=$1 AND id=$2 RETURNING fence`, account, act.ID, now.Add(15*time.Second), now).Scan(&claim.Fence)
		if err != nil {
			return err
		}
		claim.Action = act
		return record(ctx, tx, account, act.ID, now, "reserved", map[string]string{"key": act.Key})
	})
	return claim, found, err
}

func (w Worker) Dispatch(ctx context.Context, account string, claim Claim, now time.Time) error {
	if claim.Fence == 0 {
		return nil
	}
	return w.Store.tx(ctx, func(tx pgx.Tx) error {
		a, paused, err := w.lock(ctx, tx, account)
		if err != nil {
			return err
		}
		act, err := scanAction(tx.QueryRow(ctx, "SELECT "+actionFields+" FROM outbox WHERE account=$1 AND id=$2 AND state='unknown' AND fence=$3",
			account, claim.Action.ID, claim.Fence))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		d, err := getDraft(ctx, tx, account, act.Draft, act.Version)
		if err != nil {
			return err
		}
		f, err := gather(ctx, tx, a, act, d, w.Mode, paused, now)
		if err != nil {
			return err
		}
		decision := Decide(f)
		if err = logDecision(ctx, tx, account, act.ID, now, f, decision); err != nil {
			return err
		}
		if decision != "allow" {
			return transition(ctx, tx, account, act, now, "held", decision, now)
		}
		act.Attempts++
		if _, err = tx.Exec(ctx, "UPDATE outbox SET attempts=$3,attempt_at=$4 WHERE account=$1 AND id=$2", account, act.ID, act.Attempts, now); err != nil {
			return err
		}
		var fault Fault
		if w.Fault != nil {
			fault = w.Fault(act)
		}
		if fault == FaultTransport {
			return transition(ctx, tx, account, act, now, "unknown", "transport_unknown", now.Add(15*time.Second))
		}
		receipt, err := w.Store.sandboxSend(ctx, account, act, d, now, fault == FaultRateLimit)
		if err != nil {
			return err
		}
		if fault == FaultRateLimit {
			return retry(ctx, tx, account, act, now, "rate_limited", 60*time.Second)
		}
		if fault == FaultAckLost {
			return transition(ctx, tx, account, act, now, "unknown", "ack_unknown", now.Add(15*time.Second))
		}
		return confirm(ctx, tx, account, act, receipt, now, "confirmed")
	})
}
func retry(ctx context.Context, tx pgx.Tx, account string, a Action, now time.Time, reason string, delay time.Duration) error {
	if a.Attempts >= 6 {
		return transition(ctx, tx, account, a, now, "held", "retry_exhausted", now)
	}
	return transition(ctx, tx, account, a, now, "queued", reason, now.Add(delay))
}
func confirm(ctx context.Context, tx pgx.Tx, account string, a Action, r ProviderReceipt, now time.Time, reason string) error {
	_, err := tx.Exec(ctx, `UPDATE outbox SET state='sent',reason=$3,receipt=$4,next_at=$5,
		attempt_at=$6,attempts=greatest(attempts,1),fence=fence+1 WHERE account=$1 AND id=$2`, account, a.ID, reason, r.ID, now, r.At)
	if err != nil {
		return err
	}
	return record(ctx, tx, account, a.ID, now, reason, r)
}
func (w Worker) reconcile(ctx context.Context, tx pgx.Tx, account string, a Action, now time.Time) error {
	r, found, err := w.Store.sandboxReceipt(ctx, tx, a.Key)
	if err != nil {
		return err
	}
	if !found {
		return retry(ctx, tx, account, a, now, "reconciled_absent", time.Second)
	}
	d, err := getDraft(ctx, tx, account, a.Draft, a.Version)
	if err != nil {
		return err
	}
	if r.Account != account || r.BodyHash != Hash(d.Parts) {
		return conflict("provider receipt mismatches outbox")
	}
	return confirm(ctx, tx, account, a, r, now, "reconciled_present")
}
func (w Worker) Run(ctx context.Context, account string, now time.Time, limit int) (int, error) {
	if limit < 1 || limit > 5000 {
		return 0, invalid("worker limit must be in [1, 5000]")
	}
	for i := 0; i < limit; i++ {
		claim, found, err := w.Reserve(ctx, account, now)
		if err != nil || !found {
			return i, err
		}
		if err = w.Dispatch(ctx, account, claim, now); err != nil {
			return i, err
		}
	}
	return limit, nil
}

func (s *Store) sandboxReceipt(ctx context.Context, q queryOne, key string) (ProviderReceipt, bool, error) {
	r := ProviderReceipt{Key: key, Simulated: true}
	err := q.QueryRow(ctx, "SELECT account,provider_id,body_hash,accepted_at FROM sandbox_receipts WHERE delivery_key=$1", key).
		Scan(&r.Account, &r.ID, &r.BodyHash, &r.At)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}
func (s *Store) sandboxSend(ctx context.Context, account string, a Action, d Draft, now time.Time, rateLimited bool) (ProviderReceipt, error) {
	r := ProviderReceipt{a.Key, account, "sim-" + a.Key, Hash(d.Parts), now.UTC(), true}
	var actual ProviderReceipt
	err := pgx.BeginFunc(ctx, s.sink, func(tx pgx.Tx) error {
		outcome := "accepted"
		if rateLimited {
			outcome = "rate_limited"
		}
		// Record every call, even when a previous call already used the key.
		// This table lives on the provider side of the outbox transaction.
		_, err := tx.Exec(ctx, `INSERT INTO sandbox_calls(account,delivery_key,body_hash,called_at,outcome)
			VALUES($1,$2,$3,$4,$5)`, r.Account, r.Key, r.BodyHash, r.At, outcome)
		if err != nil || rateLimited {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO sandbox_receipts VALUES($1,$2,$3,$4,$5) ON CONFLICT(delivery_key) DO NOTHING`, r.Key, r.Account, r.ID, r.BodyHash, r.At)
		if err != nil {
			return err
		}
		var found bool
		actual, found, err = s.sandboxReceipt(ctx, tx, a.Key)
		if err == nil && (!found || actual.Account != account || actual.BodyHash != r.BodyHash) {
			return conflict("provider receipt collision")
		}
		return err
	})
	return actual, err
}

type ProviderCall struct {
	Sequence int64     `json:"sequence"`
	Account  string    `json:"account"`
	Key      string    `json:"key"`
	BodyHash string    `json:"bodyHash"`
	At       time.Time `json:"at"`
	Outcome  string    `json:"outcome"`
}

func (s *Store) ProviderCalls(ctx context.Context, account string, after int64, limit int) ([]ProviderCall, error) {
	if after < 0 || limit < 1 || limit > 5000 {
		return nil, invalid("invalid sandbox call page")
	}
	rows, err := s.db.Query(ctx, `SELECT sequence,delivery_key,body_hash,called_at,outcome FROM sandbox_calls
		WHERE account=$1 AND sequence>$2 ORDER BY sequence LIMIT $3`, account, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ProviderCall, error) {
		call := ProviderCall{Account: account}
		err := row.Scan(&call.Sequence, &call.Key, &call.BodyHash, &call.At, &call.Outcome)
		return call, err
	})
}
func (s *Store) Receipts(ctx context.Context, account, after string, limit int) ([]ProviderReceipt, error) {
	if limit < 1 || limit > 5000 {
		return nil, invalid("invalid receipt page")
	}
	rows, err := s.db.Query(ctx, `SELECT delivery_key,provider_id,body_hash,accepted_at FROM sandbox_receipts
		WHERE account=$1 AND delivery_key>$2 ORDER BY delivery_key LIMIT $3`, account, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ProviderReceipt, error) {
		r := ProviderReceipt{Account: account, Simulated: true}
		err := row.Scan(&r.Key, &r.ID, &r.BodyHash, &r.At)
		return r, err
	})
}
