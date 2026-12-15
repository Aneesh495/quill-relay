package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Aneesh495/quill-relay/internal/quill"
)

//go:embed static
var assets embed.FS

type Studio struct {
	DB      *quill.Store
	Account string
	Mode    string
	Clock   func() time.Time
}

type dashboard struct {
	Account     quill.Account      `json:"account"`
	Mode        string             `json:"mode"`
	GlobalPause bool               `json:"globalPause"`
	Now         time.Time          `json:"now"`
	Actions     []quill.Action     `json:"actions"`
	Drafts      []quill.Draft      `json:"drafts"`
	Research    []quill.Suggestion `json:"research"`
	Series      []quill.Series     `json:"series"`
	Slots       []quill.Slot       `json:"slots"`
	Mix         []quill.MixRow     `json:"mix"`
}

type operation func(http.ResponseWriter, *http.Request) (any, error)

func reply(w http.ResponseWriter, value any, status int) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("response encode: %v", err)
	}
}
func api(fn operation) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		value, err := fn(w, r)
		if err == nil {
			reply(w, value, http.StatusOK)
			return
		}
		if problem, ok := quill.AsProblem(err); ok {
			status := http.StatusBadRequest
			switch problem.Code {
			case "missing":
				status = http.StatusNotFound
			case "conflict":
				status = http.StatusConflict
			}
			reply(w, problem, status)
			return
		}
		log.Printf("studio %s: %v", r.URL.Path, err)
		reply(w, &quill.Problem{Code: "internal", Message: "Operation failed. Check the service log."}, http.StatusInternalServerError)
	}
}
func decode[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var value T
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return value, &quill.Problem{Code: "invalid", Message: "application/json required"}
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&value); err != nil {
		return value, &quill.Problem{Code: "invalid", Message: err.Error()}
	}
	if err = decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return value, &quill.Problem{Code: "invalid", Message: "expected one JSON object"}
	}
	return value, nil
}
func edit[T any](s Studio, fn func(context.Context, T, time.Time) (any, error)) http.HandlerFunc {
	return api(func(w http.ResponseWriter, r *http.Request) (any, error) {
		value, err := decode[T](w, r)
		if err != nil {
			return nil, err
		}
		return fn(r.Context(), value, s.now())
	})
}
func (s Studio) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}
func (s Studio) dashboard(r *http.Request) (dashboard, error) {
	ctx := r.Context()
	d := dashboard{Mode: s.Mode, Now: s.now()}
	var err error
	if d.Account, err = s.DB.Account(ctx, s.Account); err != nil {
		return d, err
	}
	if d.GlobalPause, err = s.DB.Paused(ctx); err != nil {
		return d, err
	}
	if d.Actions, err = s.DB.Actions(ctx, s.Account, r.URL.Query().Get("after"), 300); err != nil {
		return d, err
	}
	if d.Drafts, err = s.DB.Drafts(ctx, s.Account); err != nil {
		return d, err
	}
	if d.Research, err = s.DB.Research(ctx, s.Account, r.URL.Query().Get("topic"), d.Now); err != nil {
		return d, err
	}
	if d.Series, err = s.DB.SeriesList(ctx, s.Account); err != nil {
		return d, err
	}
	windowEnd := d.Now.AddDate(0, 0, 7)
	if d.Mix, err = s.DB.UpcomingMix(ctx, d.Account, d.Now, windowEnd); err != nil {
		return d, err
	}
	d.Slots, err = quill.Preview(d.Account.Policy.Calendar, d.Now, windowEnd)
	if len(d.Slots) > 100 {
		d.Slots = d.Slots[:100]
	}
	return d, err
}

type policyEdit struct {
	Revision int          `json:"revision"`
	Policy   quill.Policy `json:"policy"`
}
type consentEdit struct {
	Actor   string `json:"actor"`
	Allowed bool   `json:"allowed"`
}
type pauseEdit struct {
	Paused bool `json:"paused"`
}
type tickEdit struct {
	Limit int `json:"limit"`
}
type actionEdit struct {
	ID  string     `json:"id"`
	Due *time.Time `json:"due"`
}
type seriesEdit struct {
	ID     string `json:"id"`
	Active bool   `json:"active"`
}

func (s Studio) Handler(host string) http.Handler {
	mux := http.NewServeMux()
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(static)))
	mux.HandleFunc("GET /api/studio", api(func(_ http.ResponseWriter, r *http.Request) (any, error) { return s.dashboard(r) }))
	mux.HandleFunc("GET /api/timeline", api(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		return s.DB.Timeline(r.Context(), s.Account, after, 500)
	}))
	mux.HandleFunc("GET /api/receipts", api(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.DB.Receipts(r.Context(), s.Account, r.URL.Query().Get("after"), 300)
	}))
	mux.HandleFunc("GET /api/provider-calls", api(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.DB.ProviderCalls(r.Context(), s.Account, 0, 300)
	}))
	mux.HandleFunc("POST /api/policy", edit(s, func(ctx context.Context, v policyEdit, now time.Time) (any, error) {
		return s.DB.PutPolicy(ctx, s.Account, v.Revision, v.Policy, now)
	}))
	mux.HandleFunc("POST /api/draft", edit(s, func(ctx context.Context, v quill.Draft, now time.Time) (any, error) {
		return v, s.DB.SaveDraft(ctx, s.Account, v, now)
	}))
	mux.HandleFunc("POST /api/approve", edit(s, func(ctx context.Context, v quill.Approval, now time.Time) (any, error) {
		return v, s.DB.Approve(ctx, s.Account, v, now)
	}))
	mux.HandleFunc("POST /api/schedule", edit(s, func(ctx context.Context, v quill.Schedule, now time.Time) (any, error) {
		return s.DB.Schedule(ctx, s.Account, v, now)
	}))
	mux.HandleFunc("POST /api/change", edit(s, func(ctx context.Context, v actionEdit, now time.Time) (any, error) {
		return v, s.DB.ChangeSchedule(ctx, s.Account, v.ID, v.Due, now)
	}))
	mux.HandleFunc("POST /api/capture", edit(s, func(ctx context.Context, v quill.Source, now time.Time) (any, error) {
		v.Captured = now
		return s.DB.Capture(ctx, s.Account, v)
	}))
	mux.HandleFunc("POST /api/interaction", edit(s, func(ctx context.Context, v quill.Interaction, now time.Time) (any, error) {
		v.At = now
		return s.DB.IngestInteraction(ctx, s.Account, v)
	}))
	mux.HandleFunc("POST /api/consent", edit(s, func(ctx context.Context, v consentEdit, now time.Time) (any, error) {
		return v, s.DB.SetConsent(ctx, s.Account, quill.Consent{Actor: v.Actor, Allowed: v.Allowed, At: now})
	}))
	mux.HandleFunc("POST /api/pause", edit(s, func(ctx context.Context, v pauseEdit, now time.Time) (any, error) {
		return v, s.DB.GlobalPause(ctx, s.Account, v.Paused, now)
	}))
	mux.HandleFunc("POST /api/series", edit(s, func(ctx context.Context, v quill.Series, now time.Time) (any, error) {
		return v, s.DB.AddSeries(ctx, s.Account, v, now)
	}))
	mux.HandleFunc("POST /api/series-edition", edit(s, func(ctx context.Context, v quill.EditionChange, now time.Time) (any, error) {
		return s.DB.ChangeEdition(ctx, s.Account, v, now)
	}))
	mux.HandleFunc("POST /api/series-status", edit(s, func(ctx context.Context, v seriesEdit, now time.Time) (any, error) {
		return v, s.DB.SetSeries(ctx, s.Account, v.ID, v.Active, now)
	}))
	mux.HandleFunc("POST /api/tick", edit(s, func(ctx context.Context, v tickEdit, now time.Time) (any, error) {
		return s.Tick(ctx, v.Limit, now)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		origin := r.Header.Get("Origin")
		if r.Host != host || origin != "" && origin != "http://"+host || strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
			http.Error(w, "Studio is restricted to its local origin.", http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s Studio) Tick(ctx context.Context, limit int, now time.Time) (map[string]int, error) {
	if limit < 1 || limit > 5000 {
		return nil, &quill.Problem{Code: "invalid", Message: "worker limit must be in [1, 5000]"}
	}
	series, err := s.DB.SeriesList(ctx, s.Account)
	if err != nil {
		return nil, err
	}
	scheduled := 0
	for _, b := range series {
		if b.Active {
			actions, err := s.DB.AdvanceSeries(ctx, s.Account, b.ID, now)
			if err != nil {
				return nil, fmt.Errorf("advance %s: %w", b.ID, err)
			}
			scheduled += len(actions)
		}
	}
	worked, err := (quill.Worker{Store: s.DB, Mode: s.Mode}).Run(ctx, s.Account, now, limit)
	return map[string]int{"scheduled": scheduled, "worked": worked}, err
}
