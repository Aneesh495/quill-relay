package quill

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type Source struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Topic     string    `json:"topic"`
	Title     string    `json:"title"`
	Text      string    `json:"text"`
	URL       string    `json:"url"`
	Published time.Time `json:"published"`
	Captured  time.Time `json:"captured"`
}
type Snapshot struct {
	Digest  string `json:"digest"`
	License string `json:"license"`
	Source
}

func allowed(policy Policy, id string) (SourceRule, bool) {
	for _, rule := range policy.Sources {
		if rule.ID == id {
			return rule, true
		}
	}
	return SourceRule{}, false
}
func (s *Store) Capture(ctx context.Context, account string, input Source) (Snapshot, error) {
	input.Published = input.Published.UTC().Truncate(time.Microsecond)
	input.Captured = input.Captured.UTC().Truncate(time.Microsecond)
	if !ID(input.ID) || !slices.Contains([]string{"rss", "licensed", "trend", "discovery"}, input.Kind) ||
		!bounded(input.Topic, 120) || !bounded(input.Title, 400) || !bounded(input.Text, 10000) || !HTTPS(input.URL) ||
		input.Published.IsZero() || input.Captured.Before(input.Published) {
		return Snapshot{}, invalid("invalid source snapshot")
	}
	var snapshot Snapshot
	err := s.tx(ctx, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, account, true)
		if err != nil {
			return err
		}
		rule, ok := allowed(a.Policy, input.ID)
		if !ok {
			return conflict("source is outside the current allowlist")
		}
		snapshot = Snapshot{License: rule.License, Source: input}
		// Stable identity ignores fetch time. The earliest captured record wins.
		snapshot.Digest = Hash(struct {
			ID, Kind, Topic, Title, Text, URL, License string
			Published                                  time.Time
		}{input.ID, input.Kind, input.Topic, input.Title, input.Text, input.URL, rule.License, input.Published})
		tag, err := tx.Exec(ctx, "INSERT INTO sources VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING",
			account, snapshot.Digest, input.ID, input.Captured, snapshot)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return tx.QueryRow(ctx, "SELECT snapshot FROM sources WHERE account=$1 AND digest=$2", account, snapshot.Digest).Scan(&snapshot)
		}
		return record(ctx, tx, account, "", input.Captured, "source", snapshot)
	})
	return snapshot, err
}

type Suggestion struct {
	Source    Snapshot `json:"source"`
	Related   []string `json:"related"`
	Freshness int      `json:"freshness"`
	Reason    string   `json:"reason"`
}

func tokens(text string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsNumber(c) }) {
		if utf8.RuneCountInString(word) >= 3 {
			out[word] = struct{}{}
		}
	}
	return out
}
func semantic(a, b map[string]struct{}) bool {
	common := 0
	for word := range a {
		if _, ok := b[word]; ok {
			common++
		}
	}
	return common >= 4 && 100*common >= 68*(len(a)+len(b)-common)
}

// Research groups against the newest representative before applying a topic filter.
func (s *Store) Research(ctx context.Context, account, topic string, now time.Time) ([]Suggestion, error) {
	a, err := s.Account(ctx, account)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, "SELECT snapshot FROM sources WHERE account=$1 AND captured_at <= $2 ORDER BY captured_at DESC,digest LIMIT 300", account, now)
	if err != nil {
		return nil, err
	}
	sources, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Snapshot, error) {
		var snapshot Snapshot
		err := row.Scan(&snapshot)
		return snapshot, err
	})
	if err != nil {
		return nil, err
	}
	out := make([]Suggestion, 0)
	keys := make([]map[string]struct{}, 0, len(sources))
	relevant := make([]bool, 0, len(sources))
	for _, src := range sources {
		if _, ok := allowed(a.Policy, src.ID); !ok {
			continue
		}
		key := tokens(src.Title + " " + src.Text)
		match := -1
		matchesTopic := topic == "" || strings.EqualFold(src.Topic, topic)
		for i, rep := range out {
			if rep.Source.Kind == src.Kind && (rep.Source.URL == src.URL || semantic(key, keys[i])) {
				match = i
				break
			}
		}
		if match >= 0 {
			out[match].Related = append(out[match].Related, src.Digest)
			relevant[match] = relevant[match] || matchesTopic
			continue
		}
		freshness := max(0, 100-int(now.Sub(src.Published).Hours())*100/a.Policy.FreshHours)
		reason := "editor_review"
		switch {
		case src.Kind == "trend":
			reason = "trend_review_only"
		case src.Kind == "discovery":
			reason = "manual_reply_only"
		case freshness == 0:
			reason = "stale_citation"
		}
		out = append(out, Suggestion{src, []string{}, freshness, reason})
		keys = append(keys, key)
		relevant = append(relevant, matchesTopic)
	}
	filtered := make([]Suggestion, 0, len(out))
	for i, row := range out {
		if relevant[i] {
			filtered = append(filtered, row)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool { return filtered[i].Freshness > filtered[j].Freshness })
	return filtered, nil
}

type Draft struct {
	ID          string   `json:"id"`
	Version     int      `json:"version"`
	Kind        string   `json:"kind"`
	Topic       string   `json:"topic"`
	Language    string   `json:"language"`
	Parts       []string `json:"parts"`
	Citations   []string `json:"citations"`
	Interaction string   `json:"interaction,omitempty"`
	AI          bool     `json:"ai"`
}

func editorialText(text string) bool {
	return bounded(text, maxPartCharacters) && !strings.ContainsAny(text, "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069") &&
		!strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' })
}

func (d Draft) Validate() error {
	if !ID(d.ID) || d.Version < 1 || !slices.Contains([]string{"evergreen", "alert", "trend", "discovery", "reply", "series"}, d.Kind) ||
		!bounded(d.Topic, 120) || !Language(d.Language) || len(d.Parts) < 1 || len(d.Parts) > 12 || len(d.Citations) > 12 ||
		(d.Kind == "reply") != ID(d.Interaction) || d.Kind != "reply" && d.Interaction != "" {
		return invalid("invalid draft, context or version")
	}
	if (d.Kind == "alert" || d.Kind == "trend" || d.Kind == "discovery") && len(d.Citations) == 0 {
		return invalid("source context requires a citation")
	}
	for _, p := range d.Parts {
		if !editorialText(p) {
			return invalid("each thread part requires 1 to 250 characters and safe text controls")
		}
	}
	seen := make(map[string]bool)
	for _, digest := range d.Citations {
		if len(digest) != 64 || seen[digest] {
			return invalid("invalid or repeated citation")
		}
		seen[digest] = true
	}
	return nil
}

func getDraft(ctx context.Context, q queryOne, account, id string, version int) (Draft, error) {
	var d Draft
	err := q.QueryRow(ctx, "SELECT body FROM drafts WHERE account=$1 AND id=$2 AND version=$3", account, id, version).Scan(&d)
	if errors.Is(err, pgx.ErrNoRows) {
		err = missing("draft version")
	}
	return d, err
}
func (s *Store) Drafts(ctx context.Context, account string) ([]Draft, error) {
	rows, err := s.db.Query(ctx, "SELECT body FROM drafts WHERE account=$1 ORDER BY at DESC,id,version DESC LIMIT 300", account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Draft, error) { var d Draft; err := row.Scan(&d); return d, err })
}
func (s *Store) SaveDraft(ctx context.Context, account string, d Draft, now time.Time) error {
	if err := d.Validate(); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, account, true)
		if err != nil {
			return err
		}
		if d.Language != a.Policy.Language {
			return invalid("draft language differs from policy")
		}
		if issue := a.Policy.CheckCopy(d.Parts); issue != nil {
			return issue
		}
		var last int
		if err = tx.QueryRow(ctx, "SELECT coalesce(max(version),0) FROM drafts WHERE account=$1 AND id=$2", account, d.ID).Scan(&last); err != nil {
			return err
		}
		if d.Version != last+1 {
			return conflict("draft version must be %d", last+1)
		}
		for _, digest := range d.Citations {
			var found bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM sources WHERE account=$1 AND digest=$2)", account, digest).Scan(&found); err != nil {
				return err
			}
			if !found {
				return missing("citation")
			}
		}
		if _, err = tx.Exec(ctx, "INSERT INTO drafts VALUES($1,$2,$3,$4,$5)", account, d.ID, d.Version, d, now); err != nil {
			return err
		}
		return record(ctx, tx, account, "", now, "draft", d)
	})
}

type Approval struct {
	Draft    string `json:"draft"`
	Version  int    `json:"version"`
	Reviewer string `json:"reviewer"`
}

func (s *Store) Approve(ctx context.Context, account string, approval Approval, now time.Time) error {
	if !ID(approval.Reviewer) {
		return invalid("reviewer identity required")
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, account, true); err != nil {
			return err
		}
		if _, err := getDraft(ctx, tx, account, approval.Draft, approval.Version); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "INSERT INTO approvals VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", account, approval.Draft, approval.Version, approval.Reviewer, now)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return record(ctx, tx, account, "", now, "approval", approval)
	})
}
