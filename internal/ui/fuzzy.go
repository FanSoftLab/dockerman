// fuzzy.go — case-insensitive subsequence fuzzy matching used by the in-section
// quick-find filter and the command palette ranking.

package ui

import (
	"sort"
	"strings"
)

// fuzzyMatch reports whether every rune of query appears in target in order
// (a subsequence match). It returns a score (higher is better) so callers can
// rank matches: consecutive runs and word-boundary hits score extra points,
// making "ngx" prefer "nginx" over "amazon-ngx-thing".
func fuzzyMatch(query, target string) (int, bool) {
	q := []rune(strings.ToLower(strings.TrimSpace(query)))
	t := []rune(strings.ToLower(target))
	if len(q) == 0 {
		return 0, true
	}
	if len(t) == 0 {
		return 0, false
	}

	score := 0
	qi := 0
	lastMatch := -2
	consecutive := 0
	for i := 0; i < len(t) && qi < len(q); i++ {
		if t[i] == q[qi] {
			bonus := 1
			if lastMatch == i-1 {
				consecutive++
				bonus += consecutive * 2
			} else {
				consecutive = 0
			}
			if i == 0 || t[i-1] == ' ' || t[i-1] == '-' || t[i-1] == '_' || t[i-1] == '/' || t[i-1] == '.' {
				bonus += 5
			}
			score += bonus
			lastMatch = i
			qi++
		}
	}
	if qi == len(q) {
		return score, true
	}
	return 0, false
}

// fuzzyFilter returns the indices of items that match query, ranked by score
// (best first) and stable for equal scores. An empty/whitespace query returns
// every index in order, so callers can reuse it unconditionally.
func fuzzyFilter(query string, items []string) []int {
	if strings.TrimSpace(query) == "" {
		out := make([]int, len(items))
		for i := range items {
			out[i] = i
		}
		return out
	}
	type scored struct {
		idx   int
		score int
	}
	matched := make([]scored, 0, len(items))
	for i, it := range items {
		if s, ok := fuzzyMatch(query, it); ok {
			matched = append(matched, scored{i, s})
		}
	}
	sort.SliceStable(matched, func(a, b int) bool {
		return matched[a].score > matched[b].score
	})
	out := make([]int, len(matched))
	for i, m := range matched {
		out[i] = m.idx
	}
	return out
}

// indexOfInt returns the position of v in s, or -1.
func indexOfInt(s []int, v int) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}
