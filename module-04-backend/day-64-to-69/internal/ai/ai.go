// Package ai sorts customer complaints into categories and priorities so
// support staff see urgent ones first. A hosted language model does the
// sorting when configured; a keyword stub does it otherwise and whenever
// the model fails, so a complaint is never lost to an outage.
package ai

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

// Categories a complaint can fall into.
var Categories = []string{"late_delivery", "wrong_item", "food_quality", "payment", "courier_conduct", "other"}

// Priorities in increasing urgency.
var Priorities = []string{"low", "medium", "high"}

// Result is a classification.
type Result struct {
	Category string `json:"category"`
	Priority string `json:"priority"`
	Summary  string `json:"summary"`
	Source   string `json:"source"` // "model" or "stub"
}

// Classifier sorts one complaint.
type Classifier interface {
	Classify(ctx context.Context, text string) (Result, error)
}

// Errors from classifiers.
var (
	ErrEmptyInput     = errors.New("ai: complaint text is empty")
	ErrBudgetExceeded = errors.New("ai: daily token budget used up")
	ErrBadAnswer      = errors.New("ai: model answer failed validation")
)

// Validate checks a result against the allowed values. Model output is
// untrusted input like any other.
func Validate(r Result) error {
	if !contains(Categories, r.Category) || !contains(Priorities, r.Priority) {
		return ErrBadAnswer
	}
	if strings.TrimSpace(r.Summary) == "" || utf8.RuneCountInString(r.Summary) > 200 || strings.ContainsAny(r.Summary, "\r\n") {
		return ErrBadAnswer
	}
	return nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Stub classifies with keyword rules. It is deterministic, free and works
// offline, which also makes it the classifier tests use.
type Stub struct{}

var stubRules = []struct {
	category string
	priority string
	words    []string
}{
	{"payment", "high", []string{"charged twice", "double charge", "refund", "telebirr", "overcharged", "payment"}},
	{"food_quality", "high", []string{"sick", "raw", "spoiled", "hair", "allergic", "food poisoning"}},
	{"courier_conduct", "medium", []string{"rude", "courier", "rider", "driver"}},
	{"wrong_item", "medium", []string{"wrong", "missing", "instead of", "not what i ordered"}},
	{"late_delivery", "medium", []string{"late", "hour", "waiting", "never arrived", "slow"}},
	{"food_quality", "low", []string{"cold", "salty", "bland", "small portion"}},
}

// Classify matches the first rule whose keyword appears in the text.
func (Stub) Classify(ctx context.Context, text string) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Result{}, ErrEmptyInput
	}
	lower := strings.ToLower(text)
	res := Result{Category: "other", Priority: "low", Source: "stub"}
	for _, rule := range stubRules {
		for _, w := range rule.words {
			if strings.Contains(lower, w) {
				res.Category, res.Priority = rule.category, rule.priority
				goto done
			}
		}
	}
done:
	res.Summary = summarize(text)
	return res, nil
}

// summarize keeps the first sentence, at most 120 characters, on one line.
func summarize(text string) string {
	s := strings.Join(strings.Fields(text), " ")
	if i := strings.IndexAny(s, ".!?"); i > 0 {
		s = s[:i+1]
	}
	if utf8.RuneCountInString(s) > 120 {
		r := []rune(s)
		s = string(r[:117]) + "..."
	}
	return s
}

// Fallback uses Primary and drops to Secondary on any error, reporting the
// error through OnError for logging and counters.
type Fallback struct {
	Primary   Classifier
	Secondary Classifier
	OnError   func(error)
}

// Classify tries Primary first.
func (f Fallback) Classify(ctx context.Context, text string) (Result, error) {
	res, err := f.Primary.Classify(ctx, text)
	if err == nil {
		return res, nil
	}
	if errors.Is(err, ErrEmptyInput) {
		return Result{}, err
	}
	if f.OnError != nil {
		f.OnError(err)
	}
	return f.Secondary.Classify(ctx, text)
}
