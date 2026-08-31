package ui

import "testing"

func TestFuzzyMatch(t *testing.T) {
	cases := []struct {
		query, target string
		want          bool
	}{
		{"", "anything", true},
		{"ngx", "nginx", true},
		{"abc", "xyz", false},
		{"doc", "docker-compose", true},
		{"NGX", "nginx", true}, // case-insensitive
		{"zzz", "nginx", false},
		{"red", "redis-cache", true},
	}
	for _, c := range cases {
		if _, ok := fuzzyMatch(c.query, c.target); ok != c.want {
			t.Fatalf("fuzzyMatch(%q,%q) ok=%v want %v", c.query, c.target, ok, c.want)
		}
	}
}

func TestFuzzyFilterEmptyReturnsAll(t *testing.T) {
	items := []string{"a", "b", "c"}
	got := fuzzyFilter("", items)
	if len(got) != 3 {
		t.Fatalf("len=%d want 3", len(got))
	}
	for i, v := range got {
		if v != i {
			t.Fatalf("empty filter should preserve order: %v", got)
		}
	}
}

func TestFuzzyFilterRanking(t *testing.T) {
	items := []string{"amazon-nginx", "nginx", "nginx-proxy", "penguin"}
	got := fuzzyFilter("ngx", items)
	if len(got) != 3 {
		t.Fatalf("len=%d want 3 (matches: %v)", len(got), got)
	}
	// "nginx" should rank first (word-boundary + consecutive bonus).
	if got[0] != 1 {
		t.Fatalf("expected nginx (idx 1) first, got %v", got)
	}
}

func TestFuzzyFilterNoMatch(t *testing.T) {
	if got := fuzzyFilter("zzz", []string{"a", "b"}); len(got) != 0 {
		t.Fatalf("expected no matches, got %v", got)
	}
}

func TestIndexOfInt(t *testing.T) {
	if indexOfInt([]int{1, 2, 3}, 2) != 1 {
		t.Fatal("should find index 1")
	}
	if indexOfInt([]int{1, 2, 3}, 9) != -1 {
		t.Fatal("should return -1")
	}
}
