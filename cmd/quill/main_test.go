package main

import (
	"context"
	"strings"
	"testing"
)

func TestHelpDoesNotRequireDatabase(t *testing.T) {
	t.Setenv("QUILL_DATABASE_URL", "")
	for _, arg := range []string{"--help", "-h", "help"} {
		if err := run(context.Background(), []string{arg}); err != nil {
			t.Errorf("quill %s without QUILL_DATABASE_URL: %v", arg, err)
		}
	}
}

func TestUnknownCommandWithoutDatabaseStillFails(t *testing.T) {
	t.Setenv("QUILL_DATABASE_URL", "")
	err := run(context.Background(), []string{"bogus"})
	if err == nil || !strings.Contains(err.Error(), "QUILL_DATABASE_URL is required") {
		t.Fatalf("expected the missing database error, got %v", err)
	}
}

func TestServeAndWorkHelpDoNotRequireDatabase(t *testing.T) {
	t.Setenv("QUILL_DATABASE_URL", "")
	for _, command := range []string{"serve", "work"} {
		for _, help := range []string{"--help", "-h"} {
			if err := run(context.Background(), []string{command, help}); err != nil {
				t.Errorf("quill %s %s without QUILL_DATABASE_URL: %v", command, help, err)
			}
		}
	}
}

func TestServeWithoutDatabaseStillRequiresIt(t *testing.T) {
	t.Setenv("QUILL_DATABASE_URL", "")
	err := run(context.Background(), []string{"serve", "--mode", "sandbox"})
	if err == nil || !strings.Contains(err.Error(), "QUILL_DATABASE_URL is required") {
		t.Fatalf("expected the missing database error, got %v", err)
	}
	if asksHelp([]string{"--account", "--", "--help"}) {
		t.Fatal("arguments after -- are positional and must not count as help")
	}
}
