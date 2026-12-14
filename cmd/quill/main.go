package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Aneesh495/quill-relay/internal/quill"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: quill version | bootstrap | demo [account]")
	}
	if args[0] == "version" {
		fmt.Println(version)
		return nil
	}
	dsn := os.Getenv("QUILL_DATABASE_URL")
	if dsn == "" {
		return errors.New("QUILL_DATABASE_URL is required")
	}
	db, err := quill.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		return err
	}
	switch args[0] {
	case "bootstrap":
		return nil
	case "demo":
		account := "demo-" + time.Now().UTC().Format("20060102T150405.000000")
		if len(args) == 2 {
			account = args[1]
		}
		result, err := db.Demo(ctx, account)
		if err != nil {
			return err
		}
		return output(result)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
func output(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
