package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Aneesh495/quill-relay/internal/evidence"
	"github.com/Aneesh495/quill-relay/internal/quill"
	"github.com/Aneesh495/quill-relay/internal/web"
	"github.com/Aneesh495/quill-relay/internal/xread"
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

const usage = "usage: quill version | bootstrap | demo [account] | serve [flags] | work [flags] | policy-export ACCOUNT | policy-import ACCOUNT REVISION FILE | rss ACCOUNT SOURCE TOPIC | x-preflight [query] | acceptance SOURCE FILE | verify SOURCE FILE"

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	// Help describes the commands and does not need a database, so answer it
	// before QUILL_DATABASE_URL is required or a connection is opened.
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		fmt.Println(usage)
		return nil
	}
	switch args[0] {
	case "version":
		fmt.Println(version)
		return nil
	case "acceptance", "verify":
		if len(args) != 3 {
			return errors.New(usage)
		}
		var captured evidence.Evidence
		var err error
		if args[0] == "acceptance" {
			dsn := os.Getenv("QUILL_DATABASE_URL")
			if dsn == "" {
				return errors.New("QUILL_DATABASE_URL is required")
			}
			captured, err = evidence.Capture(ctx, dsn, args[1])
			if err == nil {
				err = evidence.Write(args[2], captured)
			}
		} else {
			captured, err = evidence.Read(args[2])
		}
		if err != nil {
			return err
		}
		summary, err := evidence.Verify(captured, args[1])
		if err != nil {
			return err
		}
		summary.NegativeControls, err = evidence.Negative(captured)
		if err != nil {
			return err
		}
		return output(summary)
	case "x-preflight":
		if len(args) > 2 {
			return errors.New(usage)
		}
		var query string
		if len(args) == 2 {
			query = args[1]
		}
		client := xread.New(os.Getenv("QUILL_X_ACCOUNT_ID"), os.Getenv("QUILL_X_USER_TOKEN"))
		report, search, err := client.Check(ctx, query)
		if printErr := output(map[string]any{"preflight": report, "search": search}); printErr != nil {
			return printErr
		}
		return err
	}
	// serve and work describe their flags without touching the database, so
	// answer a help request before QUILL_DATABASE_URL is required.
	if (args[0] == "serve" || args[0] == "work") && asksHelp(args[1:]) {
		studioFlagSet(args[0], os.Stdout).PrintDefaults()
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
		if len(args) != 1 {
			return errors.New(usage)
		}
		return nil
	case "demo":
		if len(args) > 2 {
			return errors.New(usage)
		}
		account := "demo-" + time.Now().UTC().Format("20060102T150405.000000")
		if len(args) == 2 {
			account = args[1]
		}
		result, err := db.Demo(ctx, account)
		if err != nil {
			return err
		}
		return output(result)
	case "serve", "work":
		return studio(ctx, db, args[0], args[1:])
	case "policy-export":
		if len(args) != 2 {
			return errors.New(usage)
		}
		account, err := db.Account(ctx, args[1])
		if err != nil {
			return err
		}
		return output(account.Policy)
	case "policy-import":
		if len(args) != 4 {
			return errors.New(usage)
		}
		revision, err := strconv.Atoi(args[2])
		if err != nil {
			return err
		}
		file, err := os.Open(args[3])
		if err != nil {
			return err
		}
		defer file.Close()
		const maxPolicy = 256 << 10
		info, err := file.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > maxPolicy {
			return errors.New("policy import requires a regular file no larger than 256 KiB")
		}
		decoder := json.NewDecoder(io.LimitReader(file, maxPolicy))
		decoder.DisallowUnknownFields()
		var policy quill.Policy
		if err = decoder.Decode(&policy); err != nil {
			return err
		}
		if err = decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
			return errors.New("expected one policy JSON object")
		}
		account, err := db.PutPolicy(ctx, args[1], revision, policy, time.Now().UTC())
		if err != nil {
			return err
		}
		return output(account)
	case "rss":
		if len(args) != 4 {
			return errors.New(usage)
		}
		sources, err := db.FetchFeed(ctx, args[1], args[2], args[3], time.Now().UTC())
		if err != nil {
			return err
		}
		return output(sources)
	default:
		return errors.New(usage)
	}
}
func output(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// asksHelp reports whether the flag package would treat these arguments as a
// help request. Scanning stops at "--", after which arguments are positional.
func asksHelp(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "-h" || arg == "-help" || arg == "--help" {
			return true
		}
	}
	return false
}

type studioOptions struct {
	flags    *flag.FlagSet
	account  *string
	address  *string
	mode     *string
	at       *string
	useDemo  *bool
	interval *time.Duration
}

func studioFlagSet(command string, output io.Writer) *flag.FlagSet {
	return studioFlags(command, output).flags
}

func studioFlags(command string, output io.Writer) studioOptions {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(output)
	return studioOptions{
		flags:    flags,
		account:  flags.String("account", "editorial", "account ID"),
		address:  flags.String("listen", "127.0.0.1:7345", "IPv4 loopback HTTP address"),
		mode:     flags.String("mode", "disabled", "disabled or sandbox"),
		at:       flags.String("at", "", "freeze the virtual sandbox clock at RFC3339 time"),
		useDemo:  flags.Bool("demo", false, "initialize the account with the virtual week"),
		interval: flags.Duration("interval", 0, "worker interval, zero for one pass"),
	}
}

func studio(ctx context.Context, db *quill.Store, command string, args []string) error {
	options := studioFlags(command, os.Stderr)
	flags := options.flags
	account := options.account
	address := options.address
	mode := options.mode
	at := options.at
	useDemo := options.useDemo
	interval := options.interval
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || !quill.ID(*account) || (*mode != "disabled" && *mode != "sandbox") || *interval < 0 || (*interval > 0 && *interval < time.Second) {
		return errors.New("invalid account, mode or interval")
	}
	var clock func() time.Time
	if *at != "" {
		if *mode != "sandbox" || *interval != 0 {
			return errors.New("frozen clock requires one-shot or browser sandbox mode")
		}
		now, err := time.Parse(time.RFC3339, *at)
		if err != nil {
			return err
		}
		clock = func() time.Time { return now }
	} else {
		clock = time.Now
	}
	_, err := db.Account(ctx, *account)
	if problem, ok := quill.AsProblem(err); ok && problem.Code == "missing" {
		if *useDemo {
			if *mode != "sandbox" {
				return errors.New("demo requires sandbox mode")
			}
			_, err = db.Demo(ctx, *account)
		} else {
			_, err = db.PutPolicy(ctx, *account, 0, quill.ExamplePolicy(), clock())
		}
	}
	if err != nil {
		return err
	}
	ui := web.Studio{DB: db, Account: *account, Mode: *mode, Clock: clock}
	if command == "work" {
		for {
			result, err := ui.Tick(ctx, 500, clock())
			if err != nil {
				return err
			}
			if err = output(result); err != nil || *interval == 0 {
				return err
			}
			timer := time.NewTimer(*interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
		}
	}
	host, _, err := net.SplitHostPort(*address)
	if err != nil || host != "127.0.0.1" {
		return errors.New("studio requires the IPv4 loopback address 127.0.0.1")
	}
	socket, err := net.Listen("tcp", *address)
	if err != nil {
		return err
	}
	defer socket.Close()
	server := &http.Server{Handler: ui.Handler(socket.Addr().String()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 45 * time.Second}
	go func() {
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(wait)
	}()
	fmt.Fprintln(os.Stderr, "Quill Relay at http://"+socket.Addr().String())
	if err = server.Serve(socket); errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
