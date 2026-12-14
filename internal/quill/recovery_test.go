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
