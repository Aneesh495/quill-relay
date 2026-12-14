package xread

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Aneesh495/quill-relay/internal/quill"
)

var digits = regexp.MustCompile(`^[0-9]{1,20}$`)

type Capability struct {
	Method    string `json:"method"`
	Path      string `json:"path"`
	Status    int    `json:"status"`
	Limit     string `json:"limit,omitempty"`
	Remaining string `json:"remaining,omitempty"`
	Reset     string `json:"reset,omitempty"`
}

type Preflight struct {
	At         time.Time    `json:"at"`
	Expected   string       `json:"expected"`
	Observed   string       `json:"observed,omitempty"`
	Identity   string       `json:"identity"`
	Search     string       `json:"search"`
	Publishing string       `json:"publishing"`
	Replies    string       `json:"replies"`
	AIReplies  string       `json:"aiReplies"`
	Rule       string       `json:"rule"`
	Checks     []Capability `json:"checks"`
	Pin        string       `json:"pin"`
}

type Client struct {
	token   string
	account string
	http    *http.Client
}

func New(account, token string) *Client {
	return &Client{token, account, &http.Client{
		Timeout:       12 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}}
}
func rateValue(h http.Header, key string) string {
	v := h.Get(key)
	if _, err := strconv.ParseUint(v, 10, 64); err == nil {
		return v
	}
	return ""
}
func (c *Client) get(ctx context.Context, path string, query url.Values) (Capability, []byte, error) {
	handle := Capability{Method: "GET", Path: path}
	u := url.URL{Scheme: "https", Host: "api.x.com", Path: path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return handle, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return handle, nil, fmt.Errorf("X %s request failed", path)
	}
	defer res.Body.Close()
	handle.Status = res.StatusCode
	handle.Limit = rateValue(res.Header, "x-rate-limit-limit")
	handle.Remaining = rateValue(res.Header, "x-rate-limit-remaining")
	handle.Reset = rateValue(res.Header, "x-rate-limit-reset")
	if res.StatusCode != http.StatusOK {
		return handle, nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 256<<10+1))
	if err != nil || len(body) > 256<<10 {
		return handle, nil, fmt.Errorf("invalid X response size for %s", path)
	}
	return handle, body, nil
}
func (c *Client) Check(ctx context.Context, query string) (Preflight, json.RawMessage, error) {
	r := Preflight{At: time.Now().UTC(), Expected: c.account, Identity: "blocked_credentials", Search: "blocked_credentials",
		Publishing: "blocked_live_adapter", Replies: "blocked_live_adapter", AIReplies: "blocked_written_x_approval", Rule: quill.RuleSet, Checks: []Capability{}}
	var payload json.RawMessage
	var runErr error
	if c.token != "" && digits.MatchString(c.account) {
		r.Identity = "not_verified"
		r.Search = "blocked_identity"
		var handle Capability
		var body []byte
		handle, body, runErr = c.get(ctx, "/2/users/me", nil)
		r.Checks = append(r.Checks, handle)
		var me struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if runErr == nil && handle.Status == http.StatusOK && json.Unmarshal(body, &me) == nil && digits.MatchString(me.Data.ID) {
			r.Observed = me.Data.ID
			if r.Observed == r.Expected {
				r.Identity = "verified"
				r.Search = "not_requested"
				if query != "" {
					if len(query) > 256 || strings.ContainsAny(query, "\r\n") {
						return r, nil, fmt.Errorf("invalid recent-search query")
					}
					handle, body, runErr = c.get(ctx, "/2/tweets/search/recent", url.Values{"query": {query}, "max_results": {"10"}, "tweet.fields": {"created_at,author_id,lang"}})
					r.Checks = append(r.Checks, handle)
					r.Search = "blocked_http"
					if runErr == nil && handle.Status == http.StatusOK && json.Valid(body) {
						r.Search = "verified"
						payload = body
					}
				}
			} else {
				r.Identity = "account_mismatch"
			}
		}
	}
	r.Pin = quill.Hash(r)
	return r, payload, runErr
}
