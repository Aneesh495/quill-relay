package xread

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPreflightUsesOnlyBoundReadCalls(t *testing.T) {
	for _, account := range []string{"42", "55"} {
		c := New(account, "synthetic-fixture-token")
		count := 0
		c.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
			count++
			want, body := "/2/users/me", `{"data":{"id":"42"}}`
			if count == 2 {
				want, body = "/2/tweets/search/recent", `{"meta":{"result_count":0}}`
			}
			if req.Method != "GET" || req.URL.Host != "api.x.com" || req.URL.Path != want || req.Header.Get("Authorization") != "Bearer synthetic-fixture-token" {
				t.Fatalf("unexpected read transport: %s %s", req.Method, req.URL)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		result, _, err := c.Check(context.Background(), "synthetic test")
		if err != nil {
			t.Fatal(err)
		}
		if result.Publishing != "blocked_live_adapter" || result.Pin == "" {
			t.Fatalf("invalid preflight: %+v", result)
		}
		if account == "42" && (count != 2 || result.Search != "verified") || account == "55" && (count != 1 || result.Identity != "account_mismatch") {
			t.Fatalf("account binding failed: count=%d %+v", count, result)
		}
	}
}
