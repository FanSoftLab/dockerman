package main

import (
	"testing"
)

func TestDefaultStyles(t *testing.T) {
	styles := DefaultStyles()
	// DefaultStyles returns a populated Styles struct; sanity-check one field.
	if styles.FieldValue.Render("x") == "" {
		t.Error("DefaultStyles() returned unusable styles")
	}
}

func TestTruncateString(t *testing.T) {
	// Test empty string
	if truncateString("", 10) != "" {
		t.Error("Expected empty string for empty input")
	}

	// Test string shorter than limit
	if truncateString("hello", 10) != "hello" {
		t.Error("Expected unchanged string for short input")
	}

	// Test string equal to limit
	if truncateString("1234567890", 10) != "1234567890" {
		t.Error("Expected unchanged string for exact length input")
	}

	// Test string longer than limit (keeps total length <= maxLen)
	if truncateString("123456789012345", 10) != "1234567..." {
		t.Error("Expected truncated string for long input")
	}

	// Test with zero width
	if truncateString("test", 0) != "" {
		t.Error("Expected empty string for zero width")
	}

	// Test with negative width (should behave like zero)
	if truncateString("test", -5) != "" {
		t.Error("Expected empty string for negative width")
	}
}
