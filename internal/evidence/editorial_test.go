package evidence

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Aneesh495/quill-relay/internal/quill"
)

func TestEditorialEvidenceReplaysWithCurrentCopyPolicy(t *testing.T) {
	dsn := os.Getenv("QUILL_DATABASE_URL")
	if dsn == "" {
		t.Skip("use make test or set QUILL_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := quill.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run, research, err := editorial(ctx, db, fmt.Sprintf("editorial-test-%x", time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyResearch(research, run.Timeline); err != nil {
		t.Fatal(err)
	}
	l, err := replay(run)
	if err != nil {
		t.Fatal(err)
	}
	if l.decisions["style"] != "style_policy_violation" || len(run.Calls) != 2 {
		t.Fatalf("expected style hold and two recorded provider calls, got %s and %d", l.decisions["style"], len(run.Calls))
	}
	if err := verifyProviderCalls(run, l); err != nil {
		t.Fatal(err)
	}
	repeated := run.Calls[len(run.Calls)-1]
	repeated.Sequence++
	run.Calls = append(run.Calls, repeated)
	if err := verifyProviderCalls(run, l); err == nil {
		t.Fatal("accepted a second provider call with an unchanged receipt")
	}
}
