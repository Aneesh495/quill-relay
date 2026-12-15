package quill

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const Version = 1
const RuleURL = "https://help.x.com/en/rules-and-policies/x-automation"
const RuleSet = "x-automation-2026-04/quill-2"

type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Problem) Error() string { return e.Code + ": " + e.Message }

func invalid(format string, args ...any) error {
	return &Problem{"invalid", fmt.Sprintf(format, args...)}
}
func conflict(format string, args ...any) error {
	return &Problem{"conflict", fmt.Sprintf(format, args...)}
}
func missing(what string) error { return &Problem{"missing", what + " was not found"} }
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

type SourceRule struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	License string `json:"license"`
}
type Mix struct {
	Evergreen int `json:"evergreen"`
	Alert     int `json:"alert"`
	Series    int `json:"series"`
}
type Policy struct {
	Version    int          `json:"version"`
	Topic      string       `json:"topic"`
	Voice      string       `json:"voice"`
	Language   string       `json:"language"`
	Style      *Style       `json:"style,omitempty"`
	Mix        Mix          `json:"mix"`
	Calendar   Calendar     `json:"calendar"`
	DailyCap   int          `json:"dailyCap"`
	FreshHours int          `json:"freshHours"`
	Sources    []SourceRule `json:"sources"`
	Replies    bool         `json:"replies"`
	Paused     bool         `json:"paused"`
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,95}$`)
var languageTag = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)

func ID(value string) bool       { return identifier.MatchString(value) }
func Language(value string) bool { return languageTag.MatchString(value) }

func HTTPS(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && len(value) <= 2048
}
func bounded(s string, n int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= n
}

func (p Policy) Validate() error {
	if p.Version != Version || !bounded(p.Topic, 120) || !bounded(p.Voice, 300) || !Language(p.Language) {
		return invalid("policy requires version 1, topic, voice and language code")
	}
	if err := p.Style.validate(); err != nil {
		return err
	}
	if min(p.Mix.Evergreen, p.Mix.Alert, p.Mix.Series) < 0 || max(p.Mix.Evergreen, p.Mix.Alert, p.Mix.Series) > 100 ||
		p.Mix.Evergreen+p.Mix.Alert+p.Mix.Series != 100 {
		return invalid("content mix must total 100 percent")
	}
	if p.DailyCap < 1 || p.DailyCap > 144 || p.FreshHours < 1 || p.FreshHours > 24*365 || len(p.Sources) > 64 {
		return invalid("dailyCap, freshHours or source count outside supported bounds")
	}
	seen := make(map[string]bool)
	for _, src := range p.Sources {
		if !ID(src.ID) || !HTTPS(src.URL) || !bounded(src.License, 120) || seen[src.ID] {
			return invalid("sources require a unique ID, HTTPS feed and license")
		}
		seen[src.ID] = true
	}
	_, err := compileCalendar(p.Calendar)
	return err
}

func Hash(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

type Account struct {
	ID       string `json:"id"`
	Revision int    `json:"revision"`
	Policy   Policy `json:"policy"`
}
type Action struct {
	ID       string    `json:"id"`
	Draft    string    `json:"draft"`
	Version  int       `json:"version"`
	Due      time.Time `json:"due"`
	Next     time.Time `json:"next"`
	State    string    `json:"state"`
	Reason   string    `json:"reason"`
	Attempts int       `json:"attempts"`
	Key      string    `json:"key"`
	Receipt  string    `json:"receipt,omitempty"`
}
type Event struct {
	Sequence int64           `json:"sequence"`
	Action   string          `json:"action,omitempty"`
	At       time.Time       `json:"at"`
	Kind     string          `json:"kind"`
	Data     json.RawMessage `json:"data"`
}
