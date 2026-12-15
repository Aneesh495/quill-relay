package quill

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const maxPartCharacters = 250

type Style struct {
	MaxPartCharacters int      `json:"maxPartCharacters,omitempty"`
	BlockedPhrases    []string `json:"blockedPhrases,omitempty"`
}

func copyProblem(code, format string, args ...any) *Problem {
	return &Problem{Code: code, Message: fmt.Sprintf(format, args...)}
}

func phraseWords(text string) string {
	folded := norm.NFC.String(cases.Fold().String(norm.NFC.String(text)))
	words := strings.FieldsFunc(folded, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	return strings.Join(words, " ")
}

func (s *Style) validate() error {
	if s == nil {
		return nil
	}
	if s.MaxPartCharacters < 0 || s.MaxPartCharacters > maxPartCharacters || len(s.BlockedPhrases) > 20 {
		return invalid("style supports a part limit up to %d and up to 20 blocked phrases", maxPartCharacters)
	}
	seen := make(map[string]bool, len(s.BlockedPhrases))
	for _, phrase := range s.BlockedPhrases {
		key := phraseWords(phrase)
		if !bounded(phrase, 60) || key == "" || !strings.ContainsFunc(key, func(r rune) bool {
			return unicode.IsLetter(r) || unicode.IsNumber(r)
		}) || seen[key] {
			return invalid("blocked phrases require distinct words or numbers and at most 60 characters")
		}
		seen[key] = true
	}
	return nil
}

func (s *Style) check(parts []string) *Problem {
	if s == nil {
		return nil
	}
	for index, part := range parts {
		if s.MaxPartCharacters > 0 && utf8.RuneCountInString(part) > s.MaxPartCharacters {
			return copyProblem("style_policy_violation", "part %d exceeds the account's %d character limit", index+1, s.MaxPartCharacters)
		}
		if len(s.BlockedPhrases) == 0 {
			continue
		}
		text := " " + phraseWords(part) + " "
		for _, phrase := range s.BlockedPhrases {
			if strings.Contains(text, " "+phraseWords(phrase)+" ") {
				return copyProblem("style_policy_violation", "part %d contains blocked phrase %q", index+1, phrase)
			}
		}
	}
	return nil
}

// CheckCopy returns the reason used when saving or dispatching a draft fails.
func (p Policy) CheckCopy(parts []string) *Problem {
	if !scriptMatches(p.Language, parts) {
		return copyProblem("script_language_mismatch", "post text uses an unexpected script for %s", p.Language)
	}
	return p.Style.check(parts)
}

var languageScripts = map[string][]*unicode.RangeTable{
	"en": {unicode.Latin}, "es": {unicode.Latin}, "fr": {unicode.Latin}, "de": {unicode.Latin},
	"it": {unicode.Latin}, "pt": {unicode.Latin}, "nl": {unicode.Latin}, "tr": {unicode.Latin},
	"ru": {unicode.Cyrillic}, "uk": {unicode.Cyrillic}, "el": {unicode.Greek}, "ar": {unicode.Arabic},
	"he": {unicode.Hebrew}, "hi": {unicode.Devanagari}, "bn": {unicode.Bengali}, "ta": {unicode.Tamil},
	"zh": {unicode.Han, unicode.Bopomofo}, "ja": {unicode.Han, unicode.Hiragana, unicode.Katakana},
	"ko": {unicode.Hangul, unicode.Han}, "th": {unicode.Thai},
}

// The check detects a dominant unexpected script in substantial copy. Locale
// tags sharing a script still require editorial review.
func scriptMatches(tag string, parts []string) bool {
	base, _, _ := strings.Cut(tag, "-")
	scripts, known := languageScripts[base]
	if !known {
		return true
	}
	letters, matching := 0, 0
	for _, part := range parts {
		for _, token := range strings.Fields(part) {
			token = strings.Trim(token, "()[]<>\"'.,;!?")
			if strings.HasPrefix(token, "@") || HTTPS(token) {
				continue
			}
			for _, r := range token {
				if !unicode.IsLetter(r) {
					continue
				}
				letters++
				if unicode.IsOneOf(scripts, r) {
					matching++
				}
			}
		}
	}
	return letters < 8 || matching*5 >= letters*2
}
