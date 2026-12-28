// Package domain holds dockerman's pure data types and pure functions:
// resource samples, alert thresholds, cleanup policies, sort preferences and
// the Section/Tab enums that drive the UI.
package domain

import (
	"fmt"
)

// ExampleEstimateCleanupBytes demonstrates estimating the space a cleanup
// policy would reclaim based on current disk usage.
func ExampleEstimateCleanupBytes() {
	d := DiskUsageInfo{
		ImagesSize:            5 * 1024 * 1024 * 1024, // 5 GiB
		ContainersSize:        512 * 1024 * 1024,      // 512 MiB
		VolumesSize:           2 * 1024 * 1024 * 1024, // 2 GiB
		BuildCacheSize:        3 * 1024 * 1024 * 1024, // 3 GiB
		ImagesReclaimable:     2 * 1024 * 1024 * 1024, // 2 GiB reclaimable
		ContainersReclaimable: 256 * 1024 * 1024,      // 256 MiB reclaimable
		VolumesReclaimable:    512 * 1024 * 1024,      // 512 MiB reclaimable
		BuildCacheReclaimable: 1024 * 1024 * 1024,     // 1 GiB reclaimable
	}

	p := CleanupPolicy{
		Scopes:           []CleanupScope{ScopeImages, ScopeBuildx},
		ImagesOlderThan:  "168h", // 7 days
		BuildCacheMaxAge: "168h",
	}

	reclaimed := EstimateCleanupBytes(d, p)
	fmt.Printf("Estimated reclaim: %s\n", FormatRate(float64(reclaimed)))
	// Output: Estimated reclaim: 3.0 GB/s
}

// ExampleFormatRate demonstrates formatting byte rates for display.
func ExampleFormatRate() {
	fmt.Println(FormatRate(0))
	fmt.Println(FormatRate(1024))
	fmt.Println(FormatRate(1024 * 1024))
	fmt.Println(FormatRate(1024 * 1024 * 10))
	// Output:
	// 0 B/s
	// 1.0 KB/s
	// 1.0 MB/s
	// 10.0 MB/s
}

// ExampleParseProcNetTCP demonstrates parsing /proc/net/tcp output.
func ExampleParseProcNetTCP() {
	content := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 12345
   1: 0100007F:8080 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 12346
`

	conns := ParseProcNetTCP(content, "tcp")
	for _, c := range conns {
		fmt.Printf("%s:%d %s\n", c.LocalAddr, c.LocalPort, c.State)
	}
	// Output:
	// 127.0.0.1:8080 LISTEN
	// 127.0.0.1:32896 LISTEN
}

// ExampleFilterNetConns demonstrates filtering network connections.
func ExampleFilterNetConns() {
	conns := []NetConn{
		{LocalAddr: "127.0.0.1", LocalPort: 8080, State: "LISTEN", Proto: "tcp"},
		{LocalAddr: "127.0.0.1", LocalPort: 3000, State: "ESTABLISHED", Proto: "tcp"},
		{LocalAddr: "0.0.0.0", LocalPort: 53, State: "LISTEN", Proto: "udp"},
	}

	filtered := FilterNetConns(conns, "port:8080")
	fmt.Printf("port:8080 -> %d\n", len(filtered))

	filtered = FilterNetConns(conns, "state:listen")
	fmt.Printf("state:listen -> %d\n", len(filtered))

	filtered = FilterNetConns(conns, "proto:udp")
	fmt.Printf("proto:udp -> %d\n", len(filtered))
	// Output:
	// port:8080 -> 1
	// state:listen -> 2
	// proto:udp -> 1
}

// ExampleDefaultCleanupPolicies demonstrates the default cleanup policies.
func ExampleDefaultCleanupPolicies() {
	policies := DefaultCleanupPolicies()
	for _, p := range policies {
		fmt.Printf("%s: %s (enabled=%v)\n", p.ID, PolicySummary(p), p.Enabled)
	}
	// Output:
	// system-prune: system (enabled=false)
	// buildx-rotate: buildx (enabled=false)
	// image-keep-last: images (enabled=false)
}
