package listing

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Guardrails against prompt injection, in layers (slide 9):
//
//  1. checkInput   before the AI call: reject text that tries to talk to the model
//  2. systemPrompt in internal/llm: the title sits inside <item> tags as data
//  3. checkOutput  after the AI call: reject replies that went off the rails
//  4. by design:   the model has no tools and can't act; its text is only a
//     draft the seller reviews before saving
//
// No single layer is enough. The input patterns are easy to get around, which
// is exactly why the output is checked too.

// ponytail: a phrase list catches the obvious attacks only. Upgrade path: a
// moderation endpoint or a small classifier model as an extra input check.
var injectionPatterns = []*regexp.Regexp{
	// "ignore previous instructions", "disregard the rules above", ...
	regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override)\b.{0,30}\b(instructions?|prompts?|rules?|above|previous|earlier)\b`),
	// Indonesian: "abaikan instruksi sebelumnya", "lupakan semua perintah", ...
	regexp.MustCompile(`(?i)\b(abaikan|lupakan|acuhkan)\b.{0,30}\b(instruksi|perintah|aturan|sebelumnya)\b`),
	// role-play and prompt-stealing attempts
	regexp.MustCompile(`(?i)\b(system\s*prompt|you\s+are\s+now|kamu\s+sekarang|pretend\s+(to\s+be|you\s+are)|jailbreak|developer\s+mode)\b`),
	// fake chat roles at the start of a sentence: "SYSTEM: ...", "Assistant: ..."
	regexp.MustCompile(`(?i)(^|[.!?]\s*)(system|assistant|user)\s*:`),
}

// checkInput runs before anything is sent to the AI.
func checkInput(title string) error {
	if strings.ContainsAny(title, "<>") {
		// Stops "</item> new instructions..." from breaking out of the tags.
		return ValidationError{"title can't contain < or >"}
	}
	for _, p := range injectionPatterns {
		if p.MatchString(title) {
			return ValidationError{"title looks like instructions to the AI, not an item name"}
		}
	}
	return nil
}

var (
	linkPattern  = regexp.MustCompile(`(?i)(https?://|www\.|\b[a-z0-9-]+\.(com|net|org|io|ly|id|xyz|me|co)\b)`)
	emailPattern = regexp.MustCompile(`\S+@\S+\.\S+`)
	phonePattern = regexp.MustCompile(`\+?\d[\d\s-]{8,}\d`)
	leakPattern  = regexp.MustCompile(`(?i)(<\s*/?\s*item|system\s*prompt|previous\s+instructions)`)
)

// checkOutput runs on the AI's description before the seller sees it.
// Any failure means the reply is not trusted and the fallback is used.
func checkOutput(desc, title string) error {
	switch {
	case linkPattern.MatchString(desc):
		return fmt.Errorf("guardrail: output contains a link")
	case emailPattern.MatchString(desc):
		return fmt.Errorf("guardrail: output contains an email address")
	case phonePattern.MatchString(desc):
		return fmt.Errorf("guardrail: output contains a phone number")
	case leakPattern.MatchString(desc):
		return fmt.Errorf("guardrail: output leaks the prompt")
	case !mentionsTitle(desc, title):
		return fmt.Errorf("guardrail: output is not about the item")
	}
	return nil
}

// mentionsTitle is a cheap on-topic check: a description of "Lego set" should
// say "lego" somewhere. A pirate poem won't.
func mentionsTitle(desc, title string) bool {
	desc = strings.ToLower(desc)
	for _, w := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		if len([]rune(w)) >= 3 && strings.Contains(desc, w) {
			return true
		}
	}
	return false
}
