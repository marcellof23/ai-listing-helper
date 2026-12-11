// Package listing is the business logic: it validates input, asks the AI for
// a draft, falls back when the AI fails, and enforces who may edit what.
// It does not know which AI provider is used (slide 6).
package listing

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/marcellof23/ai-listing-helper/internal/llm"
)

// Categories and conditions are product rules, so they live here, not in the AI client.
var (
	Categories = []string{"electronics", "fashion", "home", "books", "toys", "sports", "other"}
	Conditions = []string{"new", "like_new", "good", "fair"}
)

var (
	ErrNotFound  = errors.New("listing not found")
	ErrForbidden = errors.New("you can only edit your own listings")
)

// ValidationError is a problem with the user's input (HTTP 400).
type ValidationError struct{ Msg string }

func (e ValidationError) Error() string { return e.Msg }

// Generator is whatever produces AI suggestions: the real client or the mock.
type Generator interface {
	Suggest(ctx context.Context, req llm.Request) (llm.Suggestion, error)
}

// Draft is what the UI shows after "Generate".
type Draft struct {
	Description string `json:"description"`
	Category    string `json:"category"`
	Source      string `json:"source"` // "ai" or "fallback"
	Note        string `json:"note,omitempty"`
}

type Listing struct {
	ID          int       `json:"id"`
	Owner       string    `json:"owner"`
	Title       string    `json:"title"`
	Condition   string    `json:"condition"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	CreatedAt   time.Time `json:"createdAt"`
}

type Service struct {
	gen     Generator
	timeout time.Duration
	store   *store
}

func NewService(gen Generator, timeout time.Duration) *Service {
	return &Service{gen: gen, timeout: timeout, store: newStore()}
}

// Draft asks the AI for a description and category. Any AI failure (timeout,
// provider error, bad output) becomes a fallback draft, never an error for the user.
func (s *Service) Draft(ctx context.Context, title, condition string) (Draft, error) {
	title = strings.TrimSpace(title)
	if err := validateTitle(title); err != nil {
		return Draft{}, err
	}
	if !slices.Contains(Conditions, condition) {
		return Draft{}, ValidationError{"condition must be one of " + strings.Join(Conditions, ", ")}
	}
	if err := checkInput(title); err != nil {
		log.Printf("guardrail: input blocked: %q", title)
		return Draft{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	sug, err := s.gen.Suggest(ctx, llm.Request{Title: title, Condition: condition, Categories: Categories})
	if err == nil {
		err = checkSuggestion(&sug, title)
	}
	if err != nil {
		log.Printf("AI draft failed, using fallback: %v", err)
		return fallbackDraft(title, condition), nil
	}
	return Draft{Description: sug.Description, Category: sug.Category, Source: "ai"}, nil
}

// checkSuggestion never trusts the model output as-is (slide 13).
func checkSuggestion(s *llm.Suggestion, title string) error {
	s.Description = strings.TrimSpace(s.Description)
	if n := utf8.RuneCountInString(s.Description); n < 20 || n > 1200 {
		return fmt.Errorf("AI description has bad length %d", n)
	}
	if err := checkOutput(s.Description, title); err != nil {
		return err
	}
	if !slices.Contains(Categories, s.Category) {
		s.Category = guessCategory(title) // keep the text, fix the category
	}
	return nil
}

// Save stores a listing for owner after validating it.
func (s *Service) Save(owner string, l Listing) (Listing, error) {
	if err := validateListing(&l); err != nil {
		return Listing{}, err
	}
	l.Owner = owner
	return s.store.add(l), nil
}

// Update changes a listing, but only if user owns it (authorization, slide 7).
func (s *Service) Update(user string, id int, l Listing) (Listing, error) {
	if err := validateListing(&l); err != nil {
		return Listing{}, err
	}
	existing, ok := s.store.get(id)
	if !ok {
		return Listing{}, ErrNotFound
	}
	if existing.Owner != user {
		return Listing{}, ErrForbidden
	}
	l.ID, l.Owner, l.CreatedAt = existing.ID, existing.Owner, existing.CreatedAt
	s.store.put(l)
	return l, nil
}

func (s *Service) List(owner string) []Listing { return s.store.byOwner(owner) }

func validateTitle(t string) error {
	if n := utf8.RuneCountInString(t); n < 3 || n > 80 {
		return ValidationError{"title must be 3 to 80 characters"}
	}
	if strings.IndexFunc(t, unicode.IsControl) >= 0 {
		return ValidationError{"title must be a single line"}
	}
	return nil
}

func validateListing(l *Listing) error {
	l.Title, l.Description = strings.TrimSpace(l.Title), strings.TrimSpace(l.Description)
	if err := validateTitle(l.Title); err != nil {
		return err
	}
	if !slices.Contains(Conditions, l.Condition) {
		return ValidationError{"condition must be one of " + strings.Join(Conditions, ", ")}
	}
	if !slices.Contains(Categories, l.Category) {
		return ValidationError{"category must be one of " + strings.Join(Categories, ", ")}
	}
	if n := utf8.RuneCountInString(l.Description); n < 1 || n > 2000 {
		return ValidationError{"description must be 1 to 2000 characters"}
	}
	return nil
}
