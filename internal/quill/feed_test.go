package quill

import (
	"net/netip"
	"testing"
	"time"
)

func TestRSSRejectsPrivateAndKeepsExactText(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "169.254.169.254", "::ffff:127.0.0.1", "64:ff9b::a00:1", "fc00::1"} {
		if publicAddress(netip.MustParseAddr(addr)) {
			t.Fatalf("resolved a private destination: %s", addr)
		}
	}
	if !publicAddress(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("rejected public address")
	}
	raw := []byte(`<rss version="2.0"><channel><item><title>Announce</title><link>https://example.org/item</link><description><![CDATA[<b>Exact source</b>]]></description><pubDate>Mon, 06 Apr 2026 12:00:00 +0000</pubDate></item><item><title>Undated</title><link>https://example.org/unknown</link></item></channel></rss>`)
	got, err := parseFeed(raw, "fixture", "Topic", time.Date(2026, 4, 6, 13, 0, 0, 0, time.UTC))
	if err != nil || len(got) != 1 || got[0].Text != "<b>Exact source</b>" {
		t.Fatalf("unexpected feed result: %v %v", got, err)
	}
}
