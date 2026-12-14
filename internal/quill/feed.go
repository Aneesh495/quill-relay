package quill

import (
	"context"
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var restrictedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("2001:db8::/32"),
}

func publicAddress(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, blocked := range restrictedNetworks {
		if blocked.Contains(a) {
			return false
		}
	}
	return true
}

func authorizedClient() *http.Client {
	dial := net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		TLSHandshakeTimeout: 5 * time.Second,
		DisableKeepAlives:   true,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, ip := range addrs {
				if !publicAddress(ip) {
					continue
				}
				conn, err := dial.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
			}
			return nil, invalid("feed has no reachable public address")
		},
	}
	return &http.Client{Transport: transport, Timeout: 12 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
}

type rss struct {
	XMLName xml.Name  `xml:"rss"`
	Items   []rssItem `xml:"channel>item"`
}
type rssItem struct {
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Content     string `xml:"encoded"`
	Link        string `xml:"link"`
	Published   string `xml:"pubDate"`
}

func parseFeed(body []byte, id, topic string, now time.Time) ([]Source, error) {
	var feed rss
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, invalid("expected an RSS document")
	}
	result := make([]Source, 0, min(len(feed.Items), 100))
	for _, item := range feed.Items {
		var at time.Time
		for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, time.RFC3339} {
			if published, err := time.Parse(layout, strings.TrimSpace(item.Published)); err == nil {
				at = published
				break
			}
		}
		if at.IsZero() || at.After(now) || !HTTPS(strings.TrimSpace(item.Link)) {
			continue
		}
		text := item.Content
		if strings.TrimSpace(text) == "" {
			text = item.Description
		}
		if !bounded(text, 10000) || !bounded(item.Title, 400) {
			continue
		}
		result = append(result, Source{id, "rss", topic, item.Title, text, strings.TrimSpace(item.Link), at, now})
		if len(result) == 100 {
			break
		}
	}
	return result, nil
}

func (s *Store) FetchFeed(ctx context.Context, account, id, topic string, now time.Time) ([]Snapshot, error) {
	a, err := s.Account(ctx, account)
	if err != nil {
		return nil, err
	}
	rule, ok := allowed(a.Policy, id)
	if !ok || !bounded(topic, 120) {
		return nil, invalid("an allowlisted feed and topic are required")
	}
	u, err := url.Parse(rule.URL)
	if err != nil || u.Port() != "" && u.Port() != "443" {
		return nil, invalid("RSS requires HTTPS on port 443")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rule.URL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/rss+xml, application/xml;q=0.9, text/xml;q=0.8")
	res, err := authorizedClient().Do(request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, invalid("feed returned HTTP %d", res.StatusCode)
	}
	const maxFeed = 1 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, maxFeed+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxFeed {
		return nil, invalid("feed exceeds 1 MiB")
	}
	items, err := parseFeed(body, id, topic, now)
	if err != nil {
		return nil, err
	}
	out := make([]Snapshot, 0, len(items))
	for _, item := range items {
		snap, err := s.Capture(ctx, account, item)
		if err != nil {
			return out, err
		}
		out = append(out, snap)
	}
	return out, nil
}
