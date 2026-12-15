package quill

import "testing"

func TestCopyPolicyChecksScriptsAndWholePhrases(t *testing.T) {
	for _, test := range []struct {
		name, language, body, want string
	}{
		{"phrase after punctuation", "en", "We have a LIMITED, OFFER today.", "style_policy_violation"},
		{"no partial word match", "en", "An unlimited offering for readers.", ""},
		{"canonical accents", "fr", "Un CAFE\u0301 GRATUIT près de la gare.", "style_policy_violation"},
		{"wrong script", "en", "これは図書館からのお知らせです。 https://example.org/an-english-url", "script_language_mismatch"},
		{"Japanese with domain", "ja", "これは図書館からのお知らせです。 https://example.org/an-english-url", ""},
		{"unknown language", "sai", "これは図書館からのお知らせです。", ""},
		{"short excerpt", "en", "東京", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := ExamplePolicy()
			p.Language = test.language
			p.Style = &Style{BlockedPhrases: []string{"limited offer", "café gratuit"}}
			issue := p.CheckCopy([]string{test.body})
			var code string
			if issue != nil {
				code = issue.Code
			}
			if code != test.want {
				t.Fatalf("got %q, want %q", code, test.want)
			}
		})
	}
}

func TestCopyStyleLengthAndValidation(t *testing.T) {
	p := ExamplePolicy()
	p.Style = &Style{MaxPartCharacters: 8}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := p.CheckCopy([]string{"Café ☕️"}); got != nil {
		t.Fatal(got)
	}
	if got := p.CheckCopy([]string{"Café at 9"}); got == nil || got.Code != "style_policy_violation" {
		t.Fatalf("expected character cap, got %v", got)
	}
	p.Style.BlockedPhrases = []string{"Act now", "ACT, NOW"}
	if err := p.Validate(); err == nil {
		t.Fatal("accepted duplicate normalized phrase")
	}
}
