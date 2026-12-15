package evidence

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Aneesh495/quill-relay/internal/quill"
)

var sha = regexp.MustCompile(`^[0-9a-f]{40}$`)

const maxBundle = 250 << 20

type Summary struct {
	Source            string         `json:"source"`
	CalendarCases     int            `json:"calendarCases"`
	CalendarSlots     int            `json:"calendarSlots"`
	StressIntents     int            `json:"stressIntents"`
	StressReceipts    int            `json:"stressReceipts"`
	StressCalls       int            `json:"stressProviderCalls"`
	StressStates      map[string]int `json:"stressStates"`
	DemoReceipts      int            `json:"demoReceipts"`
	EditorialReceipts int            `json:"editorialReceipts"`
	NegativeControls  []string       `json:"negativeControls,omitempty"`
	Timings           []Timing       `json:"timings"`
	Live              string         `json:"live"`
}

func Write(path string, e Evidence) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".quill-evidence-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writer := gzip.NewWriter(file)
	if err = json.NewEncoder(writer).Encode(e); err != nil {
		file.Close()
		return err
	}
	if err = writer.Close(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
func Read(path string) (Evidence, error) {
	var e Evidence
	file, err := os.Open(path)
	if err != nil {
		return e, err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return e, err
	}
	defer reader.Close()
	limited := &io.LimitedReader{R: reader, N: maxBundle + 1}
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&e); err != nil {
		return e, err
	}
	if err = decoder.Decode(new(any)); !errors.Is(err, io.EOF) || limited.N <= 0 {
		return e, fmt.Errorf("evidence exceeds format limits or has trailing data")
	}
	return e, nil
}
func eventAs[T any](event quill.Event) (T, error) {
	var v T
	err := json.Unmarshal(event.Data, &v)
	return v, err
}

type draftKey struct {
	id      string
	version int
}
type activeEffect struct{ content, interaction, day string }
type ledger struct {
	account      string
	policy       quill.Account
	global       bool
	actions      map[string]quill.Action
	drafts       map[draftKey]quill.Draft
	latest       map[string]int
	citations    map[string]quill.Snapshot
	approvals    map[draftKey]time.Time
	consent      map[string]quill.Consent
	incoming     map[string]quill.Interaction
	inflight     map[string]activeEffect
	bodies       map[string]int
	interactions map[string]int
	days         map[string]int
	decisions    map[string]string
	confirmed    map[string]quill.ProviderReceipt
	faults       map[string]map[string]int
}

func newLedger(account string) *ledger {
	return &ledger{account: account, actions: map[string]quill.Action{}, drafts: map[draftKey]quill.Draft{},
		latest: map[string]int{}, citations: map[string]quill.Snapshot{}, approvals: map[draftKey]time.Time{},
		consent: map[string]quill.Consent{}, incoming: map[string]quill.Interaction{}, inflight: map[string]activeEffect{},
		bodies: map[string]int{}, interactions: map[string]int{}, days: map[string]int{}, decisions: map[string]string{},
		confirmed: map[string]quill.ProviderReceipt{}, faults: map[string]map[string]int{}}
}
func normalized(parts []string) string {
	var comparable []string
	for _, part := range parts {
		comparable = append(comparable, strings.Join(strings.Fields(strings.ToLower(part)), " "))
	}
	return quill.Hash(comparable)
}
func (l *ledger) release(id string) {
	previous, exists := l.inflight[id]
	if !exists {
		return
	}
	delete(l.inflight, id)
	l.bodies[previous.content]--
	l.interactions[previous.interaction]--
	l.days[previous.day]--
}
func (l *ledger) reserve(id string, at time.Time) error {
	act, ok := l.actions[id]
	if !ok {
		return fmt.Errorf("reserve without scheduled action %s", id)
	}
	draft, ok := l.drafts[draftKey{act.Draft, act.Version}]
	if !ok {
		return fmt.Errorf("reserve without draft %s", id)
	}
	loc, err := time.LoadLocation(l.policy.Policy.Calendar.Zone)
	if err != nil {
		return err
	}
	l.release(id)
	active := activeEffect{normalized(draft.Parts), draft.Interaction, at.In(loc).Format(time.DateOnly)}
	l.inflight[id] = active
	l.bodies[active.content]++
	l.interactions[active.interaction]++
	l.days[active.day]++
	return nil
}
func (l *ledger) factCheck(act quill.Action, event quill.Event, receipt quill.DecisionReceipt) error {
	draftID := draftKey{act.Draft, act.Version}
	d, ok := l.drafts[draftID]
	if !ok {
		return fmt.Errorf("decision %s references missing draft", act.ID)
	}
	clock := event.At
	p := l.policy.Policy
	loc, err := time.LoadLocation(p.Calendar.Zone)
	if err != nil {
		return err
	}
	label := clock.In(loc).Format("15:04")
	quiet := false
	if q := p.Calendar.Quiet; q != nil {
		quiet = (q.Start < q.End && label >= q.Start && label < q.End) || (q.Start > q.End && (label >= q.Start || label < q.End))
	}
	incoming, hasInteraction := l.incoming[d.Interaction]
	consent, hasConsent := l.consent[incoming.Actor]
	approved, hasApproval := l.approvals[draftID]
	zoneDate := clock.In(loc).Format(time.DateOnly)
	body := normalized(d.Parts)
	otherBody, otherInteraction, otherDay := l.bodies[body], l.interactions[d.Interaction], l.days[zoneDate]
	if effect, active := l.inflight[act.ID]; active {
		if effect.content == body {
			otherBody--
		}
		if effect.interaction == d.Interaction {
			otherInteraction--
		}
		if effect.day == zoneDate {
			otherDay--
		}
	}
	provider := "sandbox"
	if act.ID == "disabled" {
		provider = "disabled"
	}
	expected := quill.Facts{Rule: "x-automation-2026-04/quill-2", PolicyRevision: l.policy.Revision, DraftHash: quill.Hash(d), Kind: d.Kind,
		Provider: provider, Disabled: provider == "disabled", Paused: l.global || p.Paused, Approved: hasApproval && !approved.After(clock),
		Latest: l.latest[d.ID] == d.Version, LanguageOK: d.Language == p.Language, Quiet: quiet, Capped: otherDay >= p.DailyCap, CitationOK: true,
		Invited:   hasInteraction && incoming.Invited && !incoming.At.After(clock),
		Consented: hasConsent && consent.Allowed && !consent.At.After(clock), Replies: p.Replies, AI: d.AI,
		DuplicateBody: otherBody > 0, DuplicateReply: d.Interaction != "" && otherInteraction > 0}
	if issue := p.CheckCopy(d.Parts); issue != nil {
		expected.CopyIssue = issue.Code
	}
	for _, digest := range d.Citations {
		src, ok := l.citations[digest]
		authorized := slices.ContainsFunc(p.Sources, func(rule quill.SourceRule) bool { return rule.ID == src.ID && rule.License == src.License })
		expected.CitationOK = expected.CitationOK && ok && authorized && !src.Captured.After(clock) && clock.Sub(src.Published) <= time.Hour*time.Duration(p.FreshHours)
		expected.Trend = expected.Trend || src.Kind == "trend"
		expected.Discovery = expected.Discovery || src.Kind == "discovery"
	}
	if receipt.Facts != expected {
		return fmt.Errorf("%s decision facts differ from replay: got %+v, expected %+v", act.ID, receipt.Facts, expected)
	}
	digest := receipt.Digest
	receipt.Digest = ""
	if digest != quill.Hash(receipt) {
		return fmt.Errorf("%s decision hash mismatch", act.ID)
	}

	eligibility := []struct {
		blocked bool
		reason  string
	}{
		{expected.Trend || d.Kind == "trend", "trend_review_only"},
		{expected.Discovery || d.Kind == "discovery", "manual_reply_only"},
		{d.Kind == "reply" && d.AI, "written_x_approval_missing"},
		{d.Kind == "reply" && !(expected.Invited && expected.Replies), "reply_ineligible"},
		{d.Kind == "reply" && !expected.Consented, "opt_in_required_or_revoked"},
		{d.Kind == "reply" && expected.DuplicateReply, "interaction_already_answered"},
		{expected.Disabled, "provider_disabled"}, {expected.Paused, "publisher_paused"},
		{!expected.Approved, "approval_required"}, {!expected.Latest, "superseded_draft"},
		{!expected.LanguageOK, "language_policy_changed"}, {expected.CopyIssue != "", expected.CopyIssue}, {!expected.CitationOK, "citation_stale_or_unapproved"},
		{expected.Quiet, "quiet_hours"}, {expected.Capped, "account_daily_cap"}, {expected.DuplicateBody, "duplicate_publication"},
	}
	outcome := "allow"
	for _, rule := range eligibility {
		if rule.blocked {
			outcome = rule.reason
			break
		}
	}
	if receipt.Outcome != outcome {
		return fmt.Errorf("semantic decision %s: received %s, replay requires %s", act.ID, receipt.Outcome, outcome)
	}
	l.decisions[act.ID] = outcome
	return nil
}

func (l *ledger) event(event quill.Event) error {
	switch event.Kind {
	case "policy":
		value, err := eventAs[quill.Account](event)
		if err != nil {
			return err
		}
		if value.ID != l.account || value.Revision != l.policy.Revision+1 {
			return errors.New("invalid policy sequence")
		}
		l.policy = value
	case "global_pause":
		value, err := eventAs[map[string]bool](event)
		if err != nil {
			return err
		}
		l.global = value["paused"]
	case "source":
		value, err := eventAs[quill.Snapshot](event)
		if err != nil {
			return err
		}
		input := struct {
			ID, Kind, Topic, Title, Text, URL, License string
			Published                                  time.Time
		}{
			value.ID, value.Kind, value.Topic, value.Title, value.Text, value.URL, value.License, value.Published}
		if value.Digest != quill.Hash(input) || !value.Captured.Equal(event.At) {
			return errors.New("source snapshot identity differs")
		}
		l.citations[value.Digest] = value
	case "draft":
		value, err := eventAs[quill.Draft](event)
		if err != nil {
			return err
		}
		if l.latest[value.ID]+1 != value.Version {
			return errors.New("draft versions are discontinuous")
		}
		l.latest[value.ID] = value.Version
		l.drafts[draftKey{value.ID, value.Version}] = value
	case "approval":
		value, err := eventAs[quill.Approval](event)
		if err != nil {
			return err
		}
		l.approvals[draftKey{value.Draft, value.Version}] = event.At
	case "interaction":
		value, err := eventAs[quill.Interaction](event)
		if err != nil {
			return err
		}
		if _, exists := l.incoming[value.ID]; exists {
			return errors.New("interaction replay created a duplicate event")
		}
		l.incoming[value.ID] = value
	case "consent":
		value, err := eventAs[quill.Consent](event)
		if err != nil {
			return err
		}
		previous, exists := l.consent[value.Actor]
		if exists && (value.At.Before(previous.At) || value.At.Equal(previous.At) && (value.Allowed || !previous.Allowed)) {
			return errors.New("stale consent changed eligibility")
		}
		l.consent[value.Actor] = value
	case "scheduled", "rescheduled", "cancelled":
		value, err := eventAs[quill.Action](event)
		if err != nil {
			return err
		}
		expected := quill.Hash([]string{"quill/v1", l.account, event.Action, value.Draft, fmt.Sprint(value.Version)})
		if value.Key != expected || value.ID != event.Action {
			return errors.New("outbox key differs")
		}
		if _, seen := l.actions[event.Action]; seen == (event.Kind == "scheduled") {
			return errors.New("invalid schedule history")
		}
		l.actions[event.Action] = value
	case "reserved":
		return l.reserve(event.Action, event.At)
	case "decision":
		act, ok := l.actions[event.Action]
		if !ok || event.At.Before(act.Due) {
			return errors.New("outbound decision has no due action")
		}
		value, err := eventAs[quill.DecisionReceipt](event)
		if err != nil {
			return err
		}
		return l.factCheck(act, event, value)
	case "confirmed", "reconciled_present":
		value, err := eventAs[quill.ProviderReceipt](event)
		if err != nil {
			return err
		}
		if _, exists := l.confirmed[event.Action]; exists {
			return errors.New("more than one confirmation for an action")
		}
		action := l.actions[event.Action]
		if l.decisions[event.Action] != "allow" || !value.Simulated || value.Key != action.Key || value.ID != "sim-"+action.Key ||
			value.Account != l.account || value.At.Before(action.Due) || value.At.After(event.At) ||
			value.BodyHash != quill.Hash(l.drafts[draftKey{action.Draft, action.Version}].Parts) {
			return fmt.Errorf("provider confirmation violates outbox for %s", event.Action)
		}
		l.confirmed[event.Action] = value
		return l.reserve(event.Action, value.At)
	default:
		if event.Action != "" {
			if l.faults[event.Action] == nil {
				l.faults[event.Action] = make(map[string]int)
			}
			l.faults[event.Action][event.Kind]++
			var state struct {
				State string `json:"state"`
			}
			if err := json.Unmarshal(event.Data, &state); err != nil {
				return err
			}
			if state.State != "unknown" {
				l.release(event.Action)
			}
		}
	}
	return nil
}
func replay(c quill.DemoResult) (*ledger, error) {
	l := newLedger(c.Account)
	var previous int64
	for _, event := range c.Timeline {
		if event.Sequence <= previous {
			return nil, fmt.Errorf("non-monotone timeline")
		}
		previous = event.Sequence
		if err := l.event(event); err != nil {
			return nil, fmt.Errorf("%s event %d %s: %w", c.Account, event.Sequence, event.Kind, err)
		}
	}
	if len(l.actions) != len(c.Actions) || len(l.confirmed) != len(c.Receipts) {
		return nil, fmt.Errorf("%s ledger counters differ", c.Account)
	}
	receipts := make(map[string]quill.ProviderReceipt, len(c.Receipts))
	for _, r := range c.Receipts {
		if _, exists := receipts[r.Key]; exists {
			return nil, errors.New("duplicate provider key")
		}
		receipts[r.Key] = r
	}
	seen := make(map[string]bool, len(c.Actions))
	for _, act := range c.Actions {
		scheduled, ok := l.actions[act.ID]
		r, received := l.confirmed[act.ID]
		if !ok || seen[act.ID] || act.Key != scheduled.Key || !act.Due.Equal(scheduled.Due) || received != (act.State == "sent") {
			return nil, fmt.Errorf("action summary differs for %s", act.ID)
		}
		seen[act.ID] = true
		if received && (act.Receipt != r.ID || quill.Hash(receipts[act.Key]) != quill.Hash(r)) {
			return nil, fmt.Errorf("receipt differs for %s", act.ID)
		}
		if !received && act.Receipt != "" {
			return nil, fmt.Errorf("unexpected receipt for %s", act.ID)
		}
		if act.State == "held" && l.decisions[act.ID] != act.Reason {
			return nil, fmt.Errorf("hold reason differs for %s", act.ID)
		}
	}
	return l, nil
}

func Verify(e Evidence, source string) (Summary, error) {
	var s Summary
	digest := e.Digest
	e.Digest = ""
	if !sha.MatchString(source) || e.Version != evidenceVersion || source != e.Source || e.Inputs != inputDigest() ||
		e.ExternalCalls != 0 || e.Platform == "" || e.Postgres == "" || e.Toolchain == "" || digest != quill.Hash(e) {
		return s, errors.New("evidence provenance or content digest differs")
	}
	s.Source = e.Source
	s.Live = "blocked: no authorized X credentials or live send"
	var err error
	s.CalendarCases = len(e.Calendar)
	s.CalendarSlots, err = verifyCalendar(e.Calendar)
	if err != nil {
		return s, err
	}
	for _, campaign := range []quill.DemoResult{e.Demo, e.Editorial} {
		state, err := replay(campaign)
		if err != nil {
			return s, err
		}
		if err = verifyProviderCalls(campaign, state); err != nil {
			return s, err
		}
	}
	if err = expectActions(e.Demo, map[string]string{
		"hours": "opt_in_required_or_revoked", "market": "trend_review_only", "swap": "reconciled_present",
	}); err != nil {
		return s, err
	}
	if err = expectActions(e.Editorial, map[string]string{
		"corrected": "confirmed", "disabled": "provider_disabled", "original": "superseded_draft", "outside": "manual_reply_only",
		"reply": "confirmed", "stale": "citation_stale_or_unapproved", "style": "style_policy_violation",
	}); err != nil {
		return s, err
	}
	s.DemoReceipts = len(e.Demo.Receipts)
	s.EditorialReceipts = len(e.Editorial.Receipts)
	if s.DemoReceipts != 1 || s.EditorialReceipts != 2 {
		return s, errors.New("editorial or demonstration receipt count differs")
	}
	if err = verifyResearch(e.Research, e.Editorial.Timeline); err != nil {
		return s, err
	}
	l, err := replay(e.Stress)
	if err != nil {
		return s, err
	}
	if err = verifyProviderCalls(e.Stress, l); err != nil {
		return s, err
	}
	s.StressStates = make(map[string]int)
	s.StressIntents = len(e.Stress.Actions)
	s.StressReceipts = len(e.Stress.Receipts)
	s.StressCalls = len(e.Stress.Calls)
	if s.StressIntents != intents || s.StressReceipts != intents*6/10 || s.StressCalls != intents*7/10 || len(l.incoming) != intents*3/10 {
		return s, fmt.Errorf("stress counters differ: %d intents, %d receipts, %d calls, %d unique interactions", s.StressIntents, s.StressReceipts, s.StressCalls, len(l.incoming))
	}
	for n, a := range e.Stress.Actions {
		reasons := []string{"confirmed", "reconciled_present", "confirmed", "confirmed", "opt_in_required_or_revoked",
			"interaction_already_answered", "confirmed", "cancelled", "written_x_approval_missing", "confirmed"}
		category := n % 10
		id := fmt.Sprintf("action-%05d", n)
		attempts := 1
		state := "sent"
		switch category {
		case 2, 6:
			attempts = 2
		case 4, 5, 8:
			attempts, state = 0, "held"
		case 7:
			attempts, state = 0, "cancelled"
		}
		if a.ID != id || a.Reason != reasons[category] || a.State != state || a.Attempts != attempts {
			return s, fmt.Errorf("stress oracle: %s ended %s/%s after %d attempts", a.ID, a.State, a.Reason, a.Attempts)
		}
		for _, pair := range []struct {
			cat  int
			name string
		}{{1, "ack_unknown"}, {2, "rate_limited"}, {6, "transport_unknown"}, {6, "reconciled_absent"}} {
			want := 0
			if category == pair.cat {
				want = 1
			}
			if l.faults[id][pair.name] != want {
				return s, fmt.Errorf("unexpected %s events for %s", pair.name, id)
			}
		}
		s.StressStates[state]++
	}
	names := []string{"calendar", "virtual-week", "editorial-and-research", "fault-replay"}
	counts := []int{s.CalendarCases, len(e.Demo.Actions), len(e.Editorial.Actions), intents}
	if len(e.Timings) != len(names) {
		return s, errors.New("missing timing stages")
	}
	for i, t := range e.Timings {
		if t.Feature != names[i] || t.Count != counts[i] || t.NS <= 0 {
			return s, errors.New("invalid timing stage")
		}
	}
	s.Timings = append(slices.Clone(e.Timings), e.Research.CaptureTiming, e.Research.GroupTiming)
	return s, nil
}

func expectActions(c quill.DemoResult, why map[string]string) error {
	if len(c.Actions) != len(why) {
		return fmt.Errorf("%s has unexpected action count", c.Account)
	}
	for _, a := range c.Actions {
		expected, ok := why[a.ID]
		if !ok || a.Reason != expected {
			return fmt.Errorf("%s action %s: expected %s, got %s", c.Account, a.ID, expected, a.Reason)
		}
		if expected == "confirmed" || expected == "reconciled_present" {
			if a.State != "sent" || a.Attempts != 1 {
				return fmt.Errorf("%s: invalid confirmed action %s", c.Account, a.ID)
			}
		} else if a.State != "held" || a.Attempts != 0 {
			return fmt.Errorf("%s: invalid held action %s", c.Account, a.ID)
		}
	}
	return nil
}

func verifyResearch(r ResearchCase, events []quill.Event) error {
	captures := make(map[string]quill.Snapshot)
	for _, event := range events {
		if event.Kind != "source" {
			continue
		}
		source, err := eventAs[quill.Snapshot](event)
		if err != nil {
			return err
		}
		captures[source.URL+"#"+source.Topic] = source
	}
	if len(captures) != 5 || r.CaptureTiming.Feature != "source-capture" || r.GroupTiming.Feature != "source-grouping" ||
		r.CaptureTiming.Count != len(captures) || r.GroupTiming.Count != len(captures) || r.CaptureTiming.NS <= 0 || r.GroupTiming.NS <= 0 {
		return errors.New("expected timing for capture and grouping of five recorded snapshots")
	}
	site := "https://field-notes.example/"
	primary := captures[site+"station#Infrastructure"]
	sameURL := captures[site+"station#Transit"]
	semantic := captures[site+"station-report#Cycling"]
	if primary.Digest == "" || primary.Digest != r.ExpectedPrimary || !slices.Equal(r.ExpectedRelated, []string{semantic.Digest, sameURL.Digest}) {
		return errors.New("research input digests differ")
	}
	if len(r.Results) != 2 || r.Results[0].Source.Digest != primary.Digest || !slices.Equal(r.Results[0].Related, r.ExpectedRelated) ||
		r.Results[1].Reason != "manual_reply_only" || r.Results[1].Source.Digest != captures[site+"conversation#Transit"].Digest {
		return errors.New("research grouping or discovery classification differs")
	}
	return nil
}

func Negative(e Evidence) ([]string, error) {
	controls := []struct {
		action, reason string
		test           quill.DemoResult
	}{
		{"market", "trend_review_only", e.Demo}, {"outside", "manual_reply_only", e.Editorial},
		{"hours", "opt_in_required_or_revoked", e.Demo}, {"action-00005", "interaction_already_answered", e.Stress},
		{"action-00008", "written_x_approval_missing", e.Stress},
		{"style", "style_policy_violation", e.Editorial},
	}
	out := make([]string, 0, len(controls)+2)
	for _, test := range controls {
		events := slices.Clone(test.test.Timeline)
		changed := false
		for i, event := range events {
			if event.Action != test.action || event.Kind != "decision" {
				continue
			}
			receipt, err := eventAs[quill.DecisionReceipt](event)
			if err != nil || receipt.Outcome != test.reason {
				return nil, fmt.Errorf("control %s has no valid baseline", test.reason)
			}
			receipt.Outcome = "allow"
			receipt.Digest = ""
			receipt.Digest = quill.Hash(receipt)
			events[i].Data, _ = json.Marshal(receipt)
			changed = true
			break
		}
		tampered := test.test
		tampered.Timeline = events
		_, err := replay(tampered)
		if !changed || err == nil || !strings.Contains(err.Error(), "semantic decision") {
			return nil, fmt.Errorf("forged allow control escaped: %s", test.reason)
		}
		out = append(out, test.reason)
	}
	// Change authoritative prior consent while preserving the successful reply's
	// historical receipt. Replay must detect the new context on its own.
	tampered := e.Editorial
	tampered.Timeline = slices.Clone(e.Editorial.Timeline)
	changed := false
	for i, event := range tampered.Timeline {
		if event.Kind != "consent" {
			continue
		}
		value, err := eventAs[quill.Consent](event)
		if err != nil {
			return nil, err
		}
		value.Allowed = false
		tampered.Timeline[i].Data, _ = json.Marshal(value)
		changed = true
		break
	}
	_, err := replay(tampered)
	if !changed || err == nil || !strings.Contains(err.Error(), "decision facts differ") {
		return nil, errors.New("prior consent mutation escaped replay")
	}
	out = append(out, "authoritative_consent_changed")

	// Adding a second provider call leaves the original idempotent receipt
	// untouched. Rehash the whole bundle to exercise the independent call check.
	if len(e.Demo.Calls) != 1 {
		return nil, errors.New("duplicate call control requires one baseline provider call")
	}
	repeated := e.Demo.Calls[0]
	repeated.Sequence++
	repeated.At = repeated.At.Add(time.Second)
	e.Demo.Calls = append(slices.Clone(e.Demo.Calls), repeated)
	e.Digest = ""
	e.Digest = quill.Hash(e)
	if _, err = Verify(e, e.Source); err == nil || !strings.Contains(err.Error(), "unexpected provider call after acceptance") {
		return nil, fmt.Errorf("duplicate provider call control escaped: %v", err)
	}
	return append(out, "duplicate_provider_call"), nil
}
