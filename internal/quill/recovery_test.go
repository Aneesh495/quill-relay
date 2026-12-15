package quill

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func acceptanceDatabase(t *testing.T) (context.Context, *Store, string) {
	t.Helper()
	dsn := os.Getenv("QUILL_DATABASE_URL")
	if dsn == "" {
		t.Skip("set QUILL_DATABASE_URL or use make test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, db, dsn
}
func TestSeriesCursorAndFencedRecovery(t *testing.T) {
	ctx, db, dsn := acceptanceDatabase(t)
	account := fmt.Sprintf("series-%x", time.Now().UnixNano())
	at := time.Date(2026, 10, 31, 15, 0, 0, 0, time.UTC)
	p := ExamplePolicy()
	p.Calendar = Calendar{Zone: "America/New_York", Preset: "custom", Times: []string{"01:30"}, Missed: "catch-up", CatchUp: 2, DailySlots: 10}
	if _, err := db.PutPolicy(ctx, account, 0, p, at); err != nil {
		t.Fatal(err)
	}
	d := Draft{ID: "field", Version: 1, Kind: "series", Topic: "Research", Language: "en", Parts: []string{"Synthetic series entry."}}
	if err := db.SaveDraft(ctx, account, d, at); err != nil {
		t.Fatal(err)
	}
	if err := db.Approve(ctx, account, Approval{d.ID, 1, "editor"}, at); err != nil {
		t.Fatal(err)
	}
	if err := db.AddSeries(ctx, account, Series{ID: "field", Draft: d.ID, Version: 1, Cursor: at}, at); err != nil {
		t.Fatal(err)
	}
	now := at.Add(48 * time.Hour)
	first, err := db.AdvanceSeries(ctx, account, "field", now)
	if err != nil || len(first) != 2 {
		t.Fatalf("first advance: count=%d err=%v", len(first), err)
	}
	if got := first[0].Due.UTC().Format(time.RFC3339); got != "2026-11-01T05:30:00Z" {
		t.Fatalf("expected first fold instant, got %s", got)
	}
	reopened, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	again, err := reopened.AdvanceSeries(ctx, account, "field", now)
	if err != nil || len(again) != 0 {
		t.Fatalf("restarted series advanced old slots: count=%d err=%v", len(again), err)
	}
	firstWorker := Worker{Store: db, Mode: "sandbox"}
	claim, found, err := firstWorker.Reserve(ctx, account, now)
	if err != nil || !found || claim.Fence == 0 {
		t.Fatalf("reserve: %+v %t %v", claim, found, err)
	}
	recovery := Worker{Store: reopened, Mode: "sandbox"}
	if _, err = recovery.Run(ctx, account, now.Add(30*time.Second), 10); err != nil {
		t.Fatal(err)
	}
	// A delayed worker cannot dispatch the stale claim after reconciliation.
	if err = firstWorker.Dispatch(ctx, account, claim, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err = recovery.Run(ctx, account, now.Add(2*time.Minute), 10); err != nil {
		t.Fatal(err)
	}
	receipts, err := reopened.Receipts(ctx, account, "", 10)
	if err != nil || len(receipts) != 1 {
		t.Fatalf("bounded recovery receipts: %v %v", receipts, err)
	}
}

func TestSeriesEditionKeepsTheCursorAndPublishesTheNextDraft(t *testing.T) {
	ctx, db, dsn := acceptanceDatabase(t)
	account := fmt.Sprintf("edition-%x", time.Now().UnixNano())
	start := time.Date(2026, 8, 5, 8, 0, 0, 0, time.UTC)
	p := ExamplePolicy()
	p.Calendar = Calendar{Zone: "UTC", Preset: "daily", DailySlots: 1, Missed: "skip"}
	if _, err := db.PutPolicy(ctx, account, 0, p, start); err != nil {
		t.Fatal(err)
	}
	save := func(version int, text string, now time.Time) {
		t.Helper()
		d := Draft{ID: "notes", Version: version, Kind: "series", Topic: "Research", Language: "en", Parts: []string{text}}
		if err := db.SaveDraft(ctx, account, d, now); err != nil {
			t.Fatal(err)
		}
	}
	approve := func(version int, now time.Time) {
		t.Helper()
		if err := db.Approve(ctx, account, Approval{"notes", version, "editor"}, now); err != nil {
			t.Fatal(err)
		}
	}
	firstClock := start.Add(time.Hour)
	secondClock := firstClock.AddDate(0, 0, 1)
	save(1, "First field note.", start)
	approve(1, start)
	if err := db.AddSeries(ctx, account, Series{ID: "field", Draft: "notes", Version: 1, Cursor: start}, start); err != nil {
		t.Fatal(err)
	}
	first, err := db.AdvanceSeries(ctx, account, "field", firstClock)
	if err != nil || len(first) != 1 || first[0].Version != 1 {
		t.Fatalf("first edition: %v %v", first, err)
	}
	if _, err = (Worker{Store: db, Mode: "sandbox"}).Run(ctx, account, firstClock, 10); err != nil {
		t.Fatal(err)
	}
	editTime := firstClock.Add(time.Hour)
	save(2, "Second field note.", editTime)
	change := EditionChange{"field", Edition{"notes", 1}, Edition{"notes", 2}}
	if _, err = db.ChangeEdition(ctx, account, change, editTime); err == nil {
		t.Fatal("accepted an unapproved edition")
	}
	approve(2, editTime)
	for i := 0; i < 2; i++ {
		series, err := db.ChangeEdition(ctx, account, change, editTime)
		if err != nil || series.Version != 2 || !series.Cursor.Equal(firstClock) {
			t.Fatalf("edition change lost cursor: %+v %v", series, err)
		}
	}
	alternative := Draft{ID: "alternative", Version: 1, Kind: "series", Topic: "Research", Language: "en", Parts: []string{"Alternative field note."}}
	if err = db.SaveDraft(ctx, account, alternative, editTime); err != nil {
		t.Fatal(err)
	}
	if err = db.Approve(ctx, account, Approval{alternative.ID, 1, "editor"}, editTime); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ChangeEdition(ctx, account, EditionChange{"field", change.Expected, Edition{alternative.ID, 1}}, editTime); err == nil {
		t.Fatal("a stale editor replaced the current edition")
	}
	reopened, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	second, err := reopened.AdvanceSeries(ctx, account, "field", secondClock)
	if err != nil || len(second) != 1 || second[0].Version != 2 || second[0].ID == first[0].ID {
		t.Fatalf("second edition: %v %v", second, err)
	}
	actions, err := reopened.Actions(ctx, account, "", 10)
	if err != nil || len(actions) != 2 {
		t.Fatalf("expected two pinned slots: %v %v", actions, err)
	}
	if _, err = (Worker{Store: reopened, Mode: "sandbox"}).Run(ctx, account, secondClock, 10); err != nil {
		t.Fatal(err)
	}
	receipts, err := reopened.Receipts(ctx, account, "", 10)
	if err != nil || len(receipts) != 2 {
		t.Fatalf("expected two editions accepted: %v %v", receipts, err)
	}
	for _, receipt := range receipts {
		if receipt.Key == second[0].Key && receipt.BodyHash == Hash([]string{"Second field note."}) {
			return
		}
	}
	t.Fatal("the second slot did not publish the new edition")
}
