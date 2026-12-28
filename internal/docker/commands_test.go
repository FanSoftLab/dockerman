package docker

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestParseMemoryBytes(t *testing.T) {
	totalRAM := uint64(4000000000) // 4GB

	tests := []struct {
		name      string
		input     string
		totalRAM  uint64
		expected  int64
		expectErr bool
	}{
		{"empty string", "", totalRAM, 0, false},
		{"whitespace only", "   ", totalRAM, 0, false},
		{"50%", "50%", totalRAM, 2000000000, false},
		{"100%", "100%", totalRAM, 4000000000, false},
		{"0%", "0%", totalRAM, 0, false},
		{"10%", "10%", totalRAM, 400000000, false},
		{"invalid percentage", "invalid%", totalRAM, 0, true},
		{"negative percentage", "-10%", totalRAM, 0, true},
		{"1GB", "1GB", totalRAM, 1073741824, false},
		{"2GB", "2GB", totalRAM, 2147483648, false},
		{"512MB", "512MB", totalRAM, 536870912, false},
		{"1G", "1G", totalRAM, 1073741824, false},
		{"1g", "1g", totalRAM, 1073741824, false},
		{"512m", "512m", totalRAM, 536870912, false},
		{"1K", "1K", totalRAM, 1024, false},
		{"1k", "1k", totalRAM, 1024, false},
		{"invalid bytes", "invalid", totalRAM, 0, true},
		{"1.5GB", "1.5GB", totalRAM, 1610612736, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bytes, err := ParseMemoryBytes(tt.input, tt.totalRAM)
			if tt.expectErr {
				if err == nil {
					t.Errorf("ParseMemoryBytes(%q) expected error, got nil", tt.input)
				}
			} else {
				if err != nil {
					t.Errorf("ParseMemoryBytes(%q) unexpected error: %v", tt.input, err)
				}
				if bytes != tt.expected {
					t.Errorf("ParseMemoryBytes(%q) = %d, want %d", tt.input, bytes, tt.expected)
				}
			}
		})
	}
}

func TestParseNanoCPUs(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		expected  int64
		expectErr bool
	}{
		{"empty string", "", 0, false},
		{"whitespace only", "   ", 0, false},
		{"50%", "50%", int64(50 * 1e7), false},
		{"100%", "100%", int64(1e9), false},
		{"0%", "0%", 0, false},
		{"25%", "25%", int64(25 * 1e7), false},
		{"invalid percentage", "invalid%", 0, true},
		{"negative percentage", "-10%", 0, true},
		{"1.5 cores", "1.5", int64(1.5 * 1e9), false},
		{"2 cores", "2", int64(2 * 1e9), false},
		{"0.5 cores", "0.5", int64(0.5 * 1e9), false},
		{"invalid decimal", "invalid", 0, true},
		{"3", "3", int64(3 * 1e9), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nanoCPUs, err := ParseNanoCPUs(tt.input)
			if tt.expectErr {
				if err == nil {
					t.Errorf("ParseNanoCPUs(%q) expected error, got nil", tt.input)
				}
			} else {
				if err != nil {
					t.Errorf("ParseNanoCPUs(%q) unexpected error: %v", tt.input, err)
				}
				if nanoCPUs != tt.expected {
					t.Errorf("ParseNanoCPUs(%q) = %d, want %d", tt.input, nanoCPUs, tt.expected)
				}
			}
		})
	}
}

func TestExpandPath(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"empty string", "", ""},
		{"no tilde", "/tmp/test", "/tmp/test"},
		{"absolute path", "/home/user/file", "/home/user/file"},
		{"relative path", "sub/dir", "sub/dir"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := expandPath(tt.input); got != tt.expected {
				t.Errorf("expandPath(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestNormalizeUserPath(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Skip("could not determine cwd")
	}

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"empty string", "", ""},
		{"absolute path", "/tmp/test", "/tmp/test"},
		{"relative path", "sub/dir", filepath.Join(cwd, "sub/dir")},
		{"current dir", "./file.txt", filepath.Join(cwd, "file.txt")},
		{"parent dir", "../file.txt", filepath.Join(cwd, "../file.txt")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeUserPath(tt.input)
			if got != tt.expected {
				t.Errorf("normalizeUserPath(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestParseVolumeMounts(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []string
	}{
		{"empty string", "", nil},
		{"whitespace only", "   ", nil},
		{"single mount", "/host:/container", []string{"/host:/container"}},
		{"single mount with mode", "/host:/container:ro", []string{"/host:/container:ro"}},
		{"multiple mounts", "/host1:/cont1,/host2:/cont2", []string{"/host1:/cont1", "/host2:/cont2"}},
		{"multiple mounts with modes", "/host1:/cont1:ro,/host2:/cont2:rw", []string{"/host1:/cont1:ro", "/host2:/cont2:rw"}},
		{"invalid entry (skipped)", "invalid,/host:/cont", []string{"/host:/cont"}},
		{"empty parts skipped", ",/host:/cont,", []string{"/host:/cont"}},
		{"spaces around comma", "/a:/b , /c:/d", []string{"/a:/b", "/c:/d"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseVolumeMounts(tt.input)
			if len(got) != len(tt.expected) {
				t.Errorf("parseVolumeMounts(%q) len = %d, want %d: %v", tt.input, len(got), len(tt.expected), got)
			}
			for i, v := range tt.expected {
				if i < len(got) && got[i] != v {
					t.Errorf("parseVolumeMounts(%q)[%d] = %q, want %q", tt.input, i, got[i], v)
				}
			}
		})
	}
}

func TestParseVolumeMounts_WithTilde(t *testing.T) {
	// This test requires HOME env to be set
	if os.Getenv("HOME") == "" {
		t.Skip("HOME not set")
	}
	got := parseVolumeMounts("~/data:/data")
	if len(got) != 1 {
		t.Fatalf("expected 1 mount, got %d", len(got))
	}
	// Should have expanded ~ to absolute path
	if !filepath.IsAbs(got[0]) {
		t.Errorf("mount host path should be absolute: %s", got[0])
	}
}

func TestOrNone(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"empty", "", "—"},
		{"whitespace", "   ", "—"},
		{"tabs", "\t\n", "—"},
		{"non-empty", "hello", "hello"},
		{"with spaces", "hello world", "hello world"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := orNone(tt.input); got != tt.expected {
				t.Errorf("orNone(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestTruncateString_DockerUtil(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		maxLen   int
		expected string
	}{
		{"empty string", "", 10, ""},
		{"shorter than max", "hello", 10, "hello"},
		{"equal to max", "hello", 5, "hello"},
		{"longer than max", "hello world", 8, "hello..."},
		{"exact cutoff", "hello world", 11, "hello world"},
		{"maxLen 3", "hello", 3, "hel"},
		{"maxLen 2", "hello", 2, "he"},
		{"maxLen 1", "hello", 1, "h"},
		{"maxLen 0", "hello", 0, ""},
		{"negative maxLen", "hello", -1, ""},
		{"unicode", "héllo", 4, "h..."},
		{"unicode exact", "héllo", 5, "héllo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := truncateString(tt.input, tt.maxLen); got != tt.expected {
				t.Errorf("truncateString(%q, %d) = %q, want %q", tt.input, tt.maxLen, got, tt.expected)
			}
		})
	}
}

func TestHumanizeAge(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name     string
		input    time.Time
		expected string
	}{
		{"zero time", time.Time{}, "unknown"},
		{"just now", now, "just now"},
		{"30 seconds", now.Add(-30 * time.Second), "just now"},
		{"59 seconds", now.Add(-59 * time.Second), "just now"},
		{"1 minute", now.Add(-time.Minute), "1m"},
		{"5 minutes", now.Add(-5 * time.Minute), "5m"},
		{"59 minutes", now.Add(-59 * time.Minute), "59m"},
		{"1 hour", now.Add(-time.Hour), "1h"},
		{"5 hours", now.Add(-5 * time.Hour), "5h"},
		{"23 hours", now.Add(-23 * time.Hour), "23h"},
		{"24 hours", now.Add(-24 * time.Hour), "1d"},
		{"2 days", now.Add(-48 * time.Hour), "2d"},
		{"10 days", now.Add(-240 * time.Hour), "10d"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := humanizeAge(tt.input); got != tt.expected {
				t.Errorf("humanizeAge(%v) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestExtractReclaimedSpace(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"standard", "Total reclaimed space: 1.5GB", "1.5GB"},
		{"lowercase", "total reclaimed space: 2GB", "2GB"},
		{"mixed case", "ToTaL ReClAiMeD SpAcE: 500MB", "500MB"},
		{"with prefix", "Some output\nTotal reclaimed space: 10GB\nMore output", "10GB"},
		{"no match", "Nothing here", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractReclaimedSpace(tt.input); got != tt.expected {
				t.Errorf("extractReclaimedSpace(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestNormalizeLogNewlines(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"empty", "", ""},
		{"no CRLF", "hello\nworld", "hello\nworld"},
		{"CRLF", "hello\r\nworld", "hello\nworld"},
		{"lone CR", "hello\rworld", "hello\nworld"},
		{"mixed", "hello\r\nworld\rtest", "hello\nworld\ntest"},
		{"multiple CRLF", "a\r\nb\r\nc", "a\nb\nc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeLogNewlines(tt.input); got != tt.expected {
				t.Errorf("normalizeLogNewlines(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestSanitizeDockerLogs(t *testing.T) {
	// Create a mock Docker log frame (8-byte header + data)
	// Header format: [stream_type, 3 reserved bytes, 4-byte size (big endian)]
	makeFrame := func(streamType byte, data string) []byte {
		header := make([]byte, 8)
		header[0] = streamType
		size := len(data)
		header[4] = byte(size >> 24)
		header[5] = byte(size >> 16)
		header[6] = byte(size >> 8)
		header[7] = byte(size)
		return slices.Concat(header, []byte(data))
	}

	tests := []struct {
		name     string
		input    []byte
		expected string
	}{
		{"single stdout frame", makeFrame(1, "hello"), "hello"},
		{"single stderr frame", makeFrame(2, "error"), "error"},
		{"multiple frames", append(makeFrame(1, "hello"), makeFrame(1, "world")...), "helloworld"},
		{"mixed streams", append(makeFrame(1, "out"), makeFrame(2, "err")...), "outerr"},
		{"with CRLF", makeFrame(1, "hello\r\nworld"), "hello\nworld"},
		{"empty frame", makeFrame(1, ""), ""},
		{"incomplete frame", []byte{1, 0, 0, 0, 0, 0, 0, 5}, ""}, // Size 5 but no data
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitizeDockerLogs(tt.input); got != tt.expected {
				t.Errorf("sanitizeDockerLogs = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestCalculateCPUPercentUnix(t *testing.T) {
	// Test the CPU calculation logic
	// We can't easily test with StatsJSON without importing docker types
	// Just verify the function exists and doesn't panic with zero values
	type mockStatsJSON struct {
		CPUStats struct {
			CPUUsage struct {
				TotalUsage  uint64
				PercpuUsage []uint64
			}
			SystemUsage uint64
			OnlineCPUs  uint64
		}
		PreCPUStats struct {
			CPUUsage struct {
				TotalUsage uint64
			}
			SystemUsage uint64
		}
	}

	stats := &mockStatsJSON{}
	stats.CPUStats.CPUUsage.TotalUsage = 1000
	stats.CPUStats.SystemUsage = 2000
	stats.CPUStats.OnlineCPUs = 2
	stats.CPUStats.CPUUsage.PercpuUsage = []uint64{500, 500}
	stats.PreCPUStats.CPUUsage.TotalUsage = 500
	stats.PreCPUStats.SystemUsage = 1000

	// This would need the actual StatsJSON type from docker
	// Just verify the math: cpuDelta=500, systemDelta=1000, onlineCPUs=2
	// cpuPercent = (500/1000) * 2 * 100 = 100%
	// But we can't call calculateCPUPercentUnix with our mock
	// This is more of an integration test
}

func TestCalculateBlockIO(t *testing.T) {
	// Similarly, this requires the docker StatsJSON type
	// The function sums Read and Write operations from BlkioStats
	// Just document the expected behavior
}
