package items

import (
	"regexp"
	"strconv"
)

func spaceKeyPattern(spaceKey string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])` + regexp.QuoteMeta(spaceKey) + `-([0-9]{1,18})(?:[^A-Za-z0-9]|$)`)
}

// FindKeys returns the distinct item numbers of the space referenced in
// texts, such as 12 for "PROD-12" in a branch name or a payload field.
func FindKeys(spaceKey string, texts ...string) []int64 {
	re := spaceKeyPattern(spaceKey)
	seen := map[int64]bool{}
	var out []int64
	for _, t := range texts {
		for _, m := range re.FindAllStringSubmatch(t, -1) {
			n, err := strconv.ParseInt(m[1], 10, 64)
			if err == nil && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}
