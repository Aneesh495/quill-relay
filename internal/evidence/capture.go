package evidence

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/Aneesh495/quill-relay/internal/quill"
)

const intents = 25000
const batch = 100
const evidenceVersion = 2

type Timing struct {
	Feature string `json:"feature"`
	Count   int    `json:"count"`
	NS      int64  `json:"ns"`
}
type ResearchCase struct {
	Results         []quill.Suggestion `json:"results"`
	ExpectedPrimary string             `json:"expectedPrimary"`
	ExpectedRelated []string           `json:"expectedRelated"`
	CaptureTiming   Timing             `json:"captureTiming"`
	GroupTiming     Timing             `json:"groupTiming"`
}
type Evidence struct {
	Version       int              `json:"version"`
	Source        string           `json:"source"`
	Toolchain     string           `json:"toolchain"`
	Platform      string           `json:"platform"`
	Postgres      string           `json:"postgres"`
	Inputs        string           `json:"inputs"`
	Calendar      []CalendarCase   `json:"calendar"`
	Demo          quill.DemoResult `json:"demo"`
	Editorial     quill.DemoResult `json:"editorial"`
	Stress        quill.DemoResult `json:"stress"`
	Research      ResearchCase     `json:"research"`
	Timings       []Timing         `json:"timings"`
	ExternalCalls int              `json:"externalCalls"`
	Digest        string           `json:"digest"`
}

func Capture(ctx context.Context, dsn, source string) (Evidence, error) {
	if !sha.MatchString(source) {
		return Evidence{}, fmt.Errorf("capture requires a full 40-character source SHA")
	}
	out := Evidence{Version: evidenceVersion, Source: source, Toolchain: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH, Inputs: inputDigest()}
	db, err := quill.Open(ctx, dsn)
	if err != nil {
		return out, err
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		return out, err
	}
	if out.Postgres, err = db.ServerVersion(ctx); err != nil {
		return out, err
	}
	logTime := func(name string, count int, start time.Time) {
		out.Timings = append(out.Timings, Timing{name, count, time.Since(start).Nanoseconds()})
	}
	start := time.Now()
	out.Calendar, err = captureCalendar()
	if err != nil {
		return out, err
	}
	logTime("calendar", len(out.Calendar), start)
	start = time.Now()
	if out.Demo, err = db.Demo(ctx, "virtual-week"); err != nil {
		return out, err
	}
	logTime("virtual-week", len(out.Demo.Actions), start)
	start = time.Now()
	if out.Editorial, out.Research, err = editorial(ctx, db, "edition"); err != nil {
		return out, err
	}
	logTime("editorial-and-research", len(out.Editorial.Actions), start)
	start = time.Now()
	if out.Stress, err = stress(ctx, db, dsn); err != nil {
		return out, err
	}
	logTime("fault-replay", intents, start)
	out.Digest = quill.Hash(out)
	return out, nil
}
func inputDigest() string {
	return quill.Hash([]any{evidenceVersion, intents, batch, quill.ExampleStart, quill.ExamplePolicy(), calendarCases(),
		"10-way stress matrix v2 with provider calls", "multi-topic editorial corrections v2 with style policy", "week demo v2 with provider calls"})
}
func collect(ctx context.Context, db *quill.Store, account string) (quill.DemoResult, error) {
	result := quill.DemoResult{Account: account}
	var after string
	for {
		page, err := db.Actions(ctx, account, after, 5000)
		if err != nil {
			return result, err
		}
		result.Actions = append(result.Actions, page...)
		if len(page) < 5000 {
			break
		}
		after = page[len(page)-1].ID
	}
	after = ""
	for {
		page, err := db.Receipts(ctx, account, after, 5000)
		if err != nil {
			return result, err
		}
		result.Receipts = append(result.Receipts, page...)
		if len(page) < 5000 {
			break
		}
		after = page[len(page)-1].Key
	}
	var sequence int64
	for {
		page, err := db.Timeline(ctx, account, sequence, 5000)
		if err != nil {
			return result, err
		}
		result.Timeline = append(result.Timeline, page...)
		if len(page) < 5000 {
			break
		}
		sequence = page[len(page)-1].Sequence
	}
	sequence = 0
	for {
		page, err := db.ProviderCalls(ctx, account, sequence, 5000)
		if err != nil {
			return result, err
		}
		result.Calls = append(result.Calls, page...)
		if len(page) < 5000 {
			break
		}
		sequence = page[len(page)-1].Sequence
	}
	return result, nil
}
func create(ctx context.Context, db *quill.Store, account string, d quill.Draft, id string, from, due time.Time) error {
	if err := db.SaveDraft(ctx, account, d, from); err != nil {
		return err
	}
	if err := db.Approve(ctx, account, quill.Approval{Draft: d.ID, Version: d.Version, Reviewer: "editor"}, from); err != nil {
		return err
	}
	_, err := db.Schedule(ctx, account, quill.Schedule{ID: id, Draft: d.ID, Version: d.Version, Due: due}, from)
	return err
}
func stress(ctx context.Context, db *quill.Store, dsn string) (quill.DemoResult, error) {
	const account = "replay"
	p := quill.ExamplePolicy()
	p.DailyCap = 144
	at := stamp("2025-01-01T15:00:00Z")
	if _, err := db.PutPolicy(ctx, account, 0, p, at.Add(-time.Hour)); err != nil {
		return quill.DemoResult{}, err
	}
	worker := quill.Worker{Store: db, Mode: "sandbox", Fault: func(a quill.Action) quill.Fault {
		if a.Attempts != 1 {
			return ""
		}
		switch a.ID[len(a.ID)-1] {
		case '1':
			return quill.FaultAckLost
		case '2':
			return quill.FaultRateLimit
		case '6':
			return quill.FaultTransport
		default:
			return ""
		}
	}}
	for day := 0; day < intents/batch; day++ {
		now := at.AddDate(0, 0, day)
		setup := now.Add(-time.Hour)
		for seq := 0; seq < batch; seq++ {
			number := day*batch + seq
			category := seq % 10
			group := fmt.Sprintf("interaction-%05d", number-category)
			id := fmt.Sprintf("action-%05d", number)
			d := quill.Draft{ID: id, Version: 1, Kind: "evergreen", Topic: "Fault replay", Language: "en", Parts: []string{fmt.Sprintf("Synthetic coverage item %05d.", number)}}
			switch category {
			case 0, 4, 8:
				d.Kind = "reply"
				d.Interaction = group + "-" + fmt.Sprint(category)
				d.AI = category == 8
				incoming := quill.Interaction{ID: d.Interaction, Actor: d.Interaction, Invited: true, At: setup}
				for attempt := 0; attempt < 2; attempt++ {
					inserted, err := worker.Store.IngestInteraction(ctx, account, incoming)
					if err != nil || inserted != (attempt == 0) {
						return quill.DemoResult{}, fmt.Errorf("duplicate input %s: inserted=%t: %v", d.Interaction, inserted, err)
					}
				}
				if err := worker.Store.SetConsent(ctx, account, quill.Consent{Actor: d.Interaction, Allowed: true, At: setup}); err != nil {
					return quill.DemoResult{}, err
				}
			case 5:
				d.Kind = "reply"
				d.Interaction = group + "-0"
			}
			if err := create(ctx, worker.Store, account, d, id, setup, now); err != nil {
				return quill.DemoResult{}, fmt.Errorf("%s: %w", id, err)
			}
			switch category {
			case 3:
				newDue := now.Add(90 * time.Second)
				if err := worker.Store.ChangeSchedule(ctx, account, id, &newDue, setup); err != nil {
					return quill.DemoResult{}, err
				}
			case 7:
				if err := worker.Store.ChangeSchedule(ctx, account, id, nil, setup); err != nil {
					return quill.DemoResult{}, err
				}
			}
		}
		for {
			claim, found, err := worker.Reserve(ctx, account, now)
			if err != nil {
				return quill.DemoResult{}, err
			}
			if !found {
				break
			}
			if strings.HasSuffix(claim.Action.ID, "4") {
				id := claim.Action.ID[len("action-"):]
				group := id[:len(id)-1] + "0"
				actor := "interaction-" + group + "-4"
				if err = worker.Store.SetConsent(ctx, account, quill.Consent{Actor: actor, Allowed: false, At: now}); err != nil {
					return quill.DemoResult{}, err
				}
				if err = worker.Store.SetConsent(ctx, account, quill.Consent{Actor: actor, Allowed: true, At: setup}); err != nil {
					return quill.DemoResult{}, err
				}
			}
			if err = worker.Dispatch(ctx, account, claim, now); err != nil {
				return quill.DemoResult{}, err
			}
		}
		if day == 0 || day == 125 {
			// A fresh connection pool takes over while sends remain ambiguous.
			newStore, err := quill.Open(ctx, dsn)
			if err != nil {
				return quill.DemoResult{}, err
			}
			if worker.Store != db {
				worker.Store.Close()
			}
			worker.Store = newStore
			defer newStore.Close()
		}
		for _, delay := range []time.Duration{15 * time.Second, 16 * time.Second, time.Minute, 90 * time.Second} {
			if _, err := worker.Run(ctx, account, now.Add(delay), batch*2); err != nil {
				return quill.DemoResult{}, err
			}
		}
		if day%50 == 49 {
			fmt.Fprintf(os.Stderr, "replayed %d/%d isolated intents\n", (day+1)*batch, intents)
		}
	}
	return collect(ctx, worker.Store, account)
}

func editorial(ctx context.Context, db *quill.Store, account string) (quill.DemoResult, ResearchCase, error) {
	var result quill.DemoResult
	var research ResearchCase
	now := quill.ExampleStart
	p := quill.ExamplePolicy()
	if _, err := db.PutPolicy(ctx, account, 0, p, now); err != nil {
		return result, research, err
	}
	capture := func(kind, topic, title, text, path string, at time.Time) (quill.Snapshot, error) {
		return db.Capture(ctx, account, quill.Source{ID: "field-notes", Kind: kind, Topic: topic, Title: title, Text: text,
			URL: "https://field-notes.example/" + path, Published: at, Captured: at})
	}
	captureStart := time.Now()
	one, err := capture("rss", "Transit", "Station bicycle racks", "Station bicycle racks open beside the central station plaza on Monday.", "station", now)
	if err != nil {
		return result, research, err
	}
	two, err := capture("rss", "Cycling", "Bicycle racks", "Central station bicycle racks open beside the station plaza Monday.", "station-report", now.Add(time.Minute))
	if err != nil {
		return result, research, err
	}
	primary, err := capture("rss", "Infrastructure", "Central racks open", "Central station bicycle racks open beside the plaza Monday.", "station", now.Add(2*time.Minute))
	if err != nil {
		return result, research, err
	}
	stale, err := capture("rss", "Garden", "Garden shift", "The library garden shift starts at nine.", "garden", now.Add(-96*time.Hour))
	if err != nil {
		return result, research, err
	}
	discovery, err := capture("discovery", "Transit", "Outside conversation", "A synthetic outside thread asks about the station opening.", "conversation", now)
	if err != nil {
		return result, research, err
	}
	research.ExpectedPrimary = primary.Digest
	research.ExpectedRelated = []string{two.Digest, one.Digest}
	research.CaptureTiming = Timing{"source-capture", 5, time.Since(captureStart).Nanoseconds()}
	groupStart := time.Now()
	research.Results, err = db.Research(ctx, account, "Transit", now.Add(time.Hour))
	research.GroupTiming = Timing{"source-grouping", 5, time.Since(groupStart).Nanoseconds()}
	if err != nil {
		return result, research, err
	}
	if _, err = db.IngestInteraction(ctx, account, quill.Interaction{ID: "requested", Actor: "reader", Invited: true, At: now}); err != nil {
		return result, research, err
	}
	if err = db.SetConsent(ctx, account, quill.Consent{Actor: "reader", Allowed: true, At: now}); err != nil {
		return result, research, err
	}
	tomorrow := now.AddDate(0, 0, 1)
	old := quill.Draft{ID: "correction", Version: 1, Kind: "alert", Topic: "Transit", Language: "en", Parts: []string{"Bicycle racks open Tuesday."}, Citations: []string{primary.Digest}}
	if err = create(ctx, db, account, old, "original", now.Add(time.Hour), tomorrow); err != nil {
		return result, research, err
	}
	corrected := old
	corrected.Version = 2
	corrected.Parts = []string{"Bicycle racks open Monday.", "The racks are beside the station plaza."}
	drafts := []struct {
		d  quill.Draft
		id string
	}{
		{corrected, "corrected"},
		{quill.Draft{ID: "style", Version: 1, Kind: "evergreen", Topic: "Garden", Language: "en", Parts: []string{"Support the garden with a limited offer."}}, "style"},
		{quill.Draft{ID: "stale", Version: 1, Kind: "alert", Topic: "Garden", Language: "en", Parts: []string{"The garden shift starts at nine."}, Citations: []string{stale.Digest}}, "stale"},
		{quill.Draft{ID: "outside", Version: 1, Kind: "discovery", Topic: "Transit", Language: "en", Parts: []string{"The racks are open on Monday."}, Citations: []string{discovery.Digest}}, "outside"},
		{quill.Draft{ID: "reply", Version: 1, Kind: "reply", Topic: "Transit", Language: "en", Parts: []string{"Parking is next to the plaza."}, Interaction: "requested"}, "reply"},
		{quill.Draft{ID: "disabled", Version: 1, Kind: "evergreen", Topic: "Garden", Language: "en", Parts: []string{"Take a notebook on your next garden walk."}}, "disabled"},
	}
	for _, item := range drafts {
		due := tomorrow
		if item.id == "disabled" {
			due = tomorrow.AddDate(0, 0, 1)
		}
		if err = create(ctx, db, account, item.d, item.id, now.Add(2*time.Hour), due); err != nil {
			return result, research, err
		}
	}
	p.Style = &quill.Style{BlockedPhrases: []string{"limited offer"}}
	if _, err = db.PutPolicy(ctx, account, 1, p, now.Add(3*time.Hour)); err != nil {
		return result, research, err
	}
	w := quill.Worker{Store: db, Mode: "sandbox"}
	if _, err = w.Run(ctx, account, tomorrow, 50); err != nil {
		return result, research, err
	}
	w.Mode = "disabled"
	if _, err = w.Run(ctx, account, tomorrow.AddDate(0, 0, 1), 50); err != nil {
		return result, research, err
	}
	result, err = collect(ctx, db, account)
	return result, research, err
}
