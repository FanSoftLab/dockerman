// Package domain holds dockerman's pure data types and pure functions:
// resource samples, alert thresholds, cleanup policies, sort preferences and
// the Section/Tab enums that drive the UI. The package imports nothing but
// the standard library, so both internal/docker and internal/ui can depend
// on it without cycles.
package domain
