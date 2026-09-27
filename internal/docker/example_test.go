// Package docker wraps the Docker Engine API and the docker/compose CLIs
// behind DockerService: every UI interaction becomes an async tea.Cmd that
// resolves into a typed message (ContainersLoadedMsg, ActionResultMsg, ...).
// The SDK client is abstracted as DockerClient so tests can mock it.
package docker

import (
	"fmt"
	"sort"

	"dockerman/internal/domain"
)

// ExampleParseMemoryBytes demonstrates parsing memory specifications.
func ExampleParseMemoryBytes() {
	// Total RAM: 16 GiB
	totalRAM := uint64(16 * 1024 * 1024 * 1024)

	inputs := []string{"512m", "2g", "50%", "1073741824", ""}
	for _, in := range inputs {
		b, err := ParseMemoryBytes(in, totalRAM)
		if err != nil {
			fmt.Printf("%q -> error: %v\n", in, err)
			continue
		}
		fmt.Printf("%q -> %d bytes (%.2f GiB)\n", in, b, float64(b)/1024/1024/1024)
	}
	// Output:
	// "512m" -> 536870912 bytes (0.50 GiB)
	// "2g" -> 2147483648 bytes (2.00 GiB)
	// "50%" -> 8589934592 bytes (8.00 GiB)
	// "1073741824" -> 1073741824 bytes (1.00 GiB)
	// "" -> 0 bytes (0.00 GiB)
}

// ExampleParseNanoCPUs demonstrates parsing CPU specifications.
func ExampleParseNanoCPUs() {
	inputs := []string{"1.5", "2", "50%", ""}
	for _, in := range inputs {
		nc, err := ParseNanoCPUs(in)
		if err != nil {
			fmt.Printf("%q -> error: %v\n", in, err)
			continue
		}
		fmt.Printf("%q -> %d nanocpus (%.2f cores)\n", in, nc, float64(nc)/1e9)
	}
	// Output:
	// "1.5" -> 1500000000 nanocpus (1.50 cores)
	// "2" -> 2000000000 nanocpus (2.00 cores)
	// "50%" -> 500000000 nanocpus (0.50 cores)
	// "" -> 0 nanocpus (0.00 cores)
}

// ExampleParseSystemDFOutput demonstrates parsing `docker system df` output.
func ExampleParseSystemDFOutput() {
	out := `Type	Total	Active	Size	Reclaimable
Images	12	10	5.2GB	2.1GB (40%)
Containers	5	3	512MB	256MB (50%)
Local Volumes	8	5	1.5GB	512MB (34%)
Build Cache	42	10	3.2GB	1.1GB (34%)`

	parsed := ParseSystemDFOutput(out)
	// Sort keys for deterministic output
	keys := make([]string, 0, len(parsed))
	for k := range parsed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, typ := range keys {
		entry := parsed[typ]
		fmt.Printf("%s: total=%d active=%d\n", typ, entry.Size, entry.Reclaimable)
	}
	// Output:
	// Build Cache: total=42 active=10
	// Containers: total=5 active=3
	// Images: total=12 active=10
	// Local Volumes: total=8 active=5
}

// ExampleParseLsLongOutput demonstrates parsing `ls -la` output.
func ExampleParseLsLongOutput() {
	out := `total 24
drwxr-xr-x 2 root root 4096 Jan 15 10:00 .
drwxr-xr-x 5 root root 4096 Jan 15 10:00 ..
-rw-r--r-- 1 root root  123 Jan 15 10:00 file1.txt
drwxr-xr-x 2 root root 4096 Jan 15 10:00 subdir
-rw-r--r-- 1 root root  456 Jan 15 10:00 file2.log`

	items := ParseLsLongOutput(out, false)
	for _, item := range items {
		if item.IsDir {
			fmt.Printf("dir %s %d\n", item.Name, item.Size)
		} else {
			fmt.Printf("file %s %d\n", item.Name, item.Size)
		}
	}
	// Output:
	// dir subdir 4096
	// file file1.txt 123
	// file file2.log 456
}

// ExampleComposeHealth demonstrates deriving compose stack health.
func ExampleComposeHealth() {
	stacks := []struct {
		name    string
		total   int
		running int
	}{
		{"webapp", 3, 3},
		{"db", 1, 0},
		{"cache", 2, 1},
		{"empty", 0, 0},
	}

	for _, s := range stacks {
		item := &domain.ComposeStackItem{
			TotalContainers: s.total,
			RunningCount:    s.running,
		}
		fmt.Printf("%s: %s\n", s.name, ComposeHealth(item))
	}
	// Output:
	// webapp: healthy
	// db: down
	// cache: degraded
	// empty: no containers
}

// ExampleFormatComposeReport demonstrates formatting compose analysis warnings.
func ExampleFormatComposeReport() {
	content := `services:
  web:
    image: nginx:latest
    ports:
      - "8080:80"
  api:
    build: .
    depends_on:
      - web
`

	_ = AnalyzeComposeFile(content)
	report := FormatComposeReport(content)
	fmt.Print(report)
	// Output:
	// No issues found in this compose file.
}
