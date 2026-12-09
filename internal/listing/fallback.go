package listing

import (
	"fmt"
	"strings"
)

// fallbackDraft is the "simpler path" from slide 15: no AI, just a template
// and keyword rules, so the product keeps working when the AI doesn't.
func fallbackDraft(title, condition string) Draft {
	cond := strings.ReplaceAll(condition, "_", " ")
	return Draft{
		Description: fmt.Sprintf("Selling: %s.\nCondition: %s.\n\nAdd details here: size, color, what's included, and any flaws.", title, cond),
		Category:    guessCategory(title),
		Source:      "fallback",
		Note:        "AI is unavailable right now, so this is a basic draft. Please edit it before saving.",
	}
}

// ponytail: first keyword match wins; good enough as a fallback, not a classifier.
var keywords = []struct {
	category string
	words    []string
}{
	{"electronics", []string{"phone", "iphone", "laptop", "camera", "headphone", "earbuds", "tablet", "console", "monitor", "keyboard"}},
	{"fashion", []string{"shirt", "dress", "jacket", "shoe", "sneaker", "bag", "watch", "hoodie", "jeans"}},
	{"books", []string{"book", "novel", "manga", "comic", "textbook"}},
	{"toys", []string{"toy", "lego", "figure", "puzzle", "doll", "plush"}},
	{"sports", []string{"bike", "bicycle", "racket", "ball", "yoga", "dumbbell", "helmet"}},
	{"home", []string{"chair", "table", "lamp", "sofa", "kettle", "rice cooker", "blender", "pan"}},
}

func guessCategory(title string) string {
	t := strings.ToLower(title)
	for _, k := range keywords {
		for _, w := range k.words {
			if strings.Contains(t, w) {
				return k.category
			}
		}
	}
	return "other"
}
