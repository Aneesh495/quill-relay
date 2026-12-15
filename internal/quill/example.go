package quill

import (
	"context"
	"time"
)

func ExamplePolicy() Policy {
	return Policy{
		Version: 1, Topic: "Neighborhood field notes", Voice: "Plain, specific, and civic-minded", Language: "en",
		Mix: Mix{50, 30, 20}, Calendar: Calendar{Zone: "America/Indiana/Indianapolis", Preset: "twice-daily", Missed: "catch-up", CatchUp: 2, DailySlots: 12},
		DailyCap: 12, FreshHours: 72, Sources: []SourceRule{{"field-notes", "https://field-notes.example/rss", "CC0-1.0 synthetic fixture"}},
		Replies: true,
	}
}

var ExampleStart = time.Date(2026, 3, 5, 14, 0, 0, 0, time.UTC)

type DemoResult struct {
	Account  string            `json:"account"`
	Actions  []Action          `json:"actions"`
	Receipts []ProviderReceipt `json:"receipts"`
	Timeline []Event           `json:"timeline"`
	Calls    []ProviderCall    `json:"sandboxCalls"`
}

// Demo uses a fresh account and the same store, worker and source contracts as the studio.
func (s *Store) Demo(ctx context.Context, account string) (DemoResult, error) {
	out := DemoResult{Account: account}
	start := ExampleStart
	_, err := s.PutPolicy(ctx, account, 0, ExamplePolicy(), start)
	if err != nil {
		return out, err
	}
	alert, err := s.Capture(ctx, account, Source{"field-notes", "rss", "Civic events", "Weekend seed swap", "The seed swap starts at ten in the east library meeting room.", "https://field-notes.example/seed-swap", start, start})
	if err != nil {
		return out, err
	}
	trend, err := s.Capture(ctx, account, Source{"field-notes", "trend", "Civic events", "Market debate", "A simulated trending subject.", "https://field-notes.example/market", start, start})
	if err != nil {
		return out, err
	}
	at := start.Add(24 * time.Hour)
	if _, err = s.IngestInteraction(ctx, account, Interaction{"question-1", "reader", true, start}); err != nil {
		return out, err
	}
	if err = s.SetConsent(ctx, account, Consent{"reader", true, start}); err != nil {
		return out, err
	}
	drafts := []Draft{
		{ID: "swap", Version: 1, Kind: "alert", Topic: "Civic events", Language: "en", Parts: []string{"Seed swap Saturday at 10 a.m. at the east library. https://field-notes.example/seed-swap"}, Citations: []string{alert.Digest}},
		{ID: "market", Version: 1, Kind: "evergreen", Topic: "Civic events", Language: "en", Parts: []string{"A local market debate is drawing attention."}, Citations: []string{trend.Digest}},
		{ID: "hours", Version: 1, Kind: "reply", Topic: "Civic events", Language: "en", Parts: []string{"The meeting room opens at ten."}, Interaction: "question-1"},
	}
	for _, d := range drafts {
		if err = s.SaveDraft(ctx, account, d, start); err != nil {
			return out, err
		}
		if err = s.Approve(ctx, account, Approval{d.ID, d.Version, "editor"}, start); err != nil {
			return out, err
		}
		if _, err = s.Schedule(ctx, account, Schedule{d.ID, d.ID, d.Version, at}, start); err != nil {
			return out, err
		}
	}
	w := Worker{Store: s, Mode: "sandbox", Fault: func(a Action) Fault {
		if a.ID == "swap" && a.Attempts == 1 {
			return FaultAckLost
		}
		return ""
	}}
	claim, _, err := w.Reserve(ctx, account, at)
	if err != nil {
		return out, err
	}
	if err = s.SetConsent(ctx, account, Consent{"reader", false, at}); err != nil {
		return out, err
	}
	if err = w.Dispatch(ctx, account, claim, at); err != nil {
		return out, err
	}
	if _, err = w.Run(ctx, account, at, 100); err != nil {
		return out, err
	}
	if _, err = w.Run(ctx, account, start.Add(7*24*time.Hour), 100); err != nil {
		return out, err
	}
	out.Actions, err = s.Actions(ctx, account, "", 100)
	if err != nil {
		return out, err
	}
	out.Receipts, err = s.Receipts(ctx, account, "", 100)
	if err != nil {
		return out, err
	}
	out.Calls, err = s.ProviderCalls(ctx, account, 0, 100)
	if err != nil {
		return out, err
	}
	out.Timeline, err = s.Timeline(ctx, account, 0, 5000)
	return out, err
}
