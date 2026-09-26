package domain

import (
	"strings"
	"testing"
)

// A real /proc/net/tcp excerpt: a listener on 20128 (00000000:4EA0), a
// listener on 5432 bound to 127.0.0.1, an established peer and a TIME_WAIT.
const procNetTCPSample = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:4EA0 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 15347 1 0000000000000000 100 0 0 10 0
   1: 0100007F:1538 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 22119 1 0000000000000000 100 0 0 10 0
   2: 1100A8C0:C1B0 0F02A8C0:01BB 01 00000000:00000000 02:00000B54 00000000  1000        0 33871 2 0000000000000000 24 4 30 10 -1
   3: 0100007F:8B5A 0100007F:1F90 06 00000000:00000000 00:00000000 00000000     0        0 0 0 0000000000000000 0 0 0 10 0
`

const procNetTCP6Sample = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 40122 1 0000000000000000 100 0 0 10 0
`

func TestParseProcNetTCP_DecodesHexAddressesAndStates(t *testing.T) {
	conns := ParseProcNetTCP(procNetTCPSample, "tcp")
	if len(conns) != 4 {
		t.Fatalf("expected 4 sockets, got %d: %+v", len(conns), conns)
	}

	// 00000000:4EA0 -> 0.0.0.0:20128, state 0A = LISTEN.
	if got := conns[0]; got.LocalAddr != "0.0.0.0" || got.LocalPort != 20128 || got.State != "LISTEN" {
		t.Errorf("row 0 decoded wrong: %+v", got)
	}
	if got := conns[0].Remote(); got != "*" {
		t.Errorf("a listener has no peer, want *, got %q", got)
	}
	if conns[0].Inode != "15347" || conns[0].UID != "0" {
		t.Errorf("uid/inode not captured: %+v", conns[0])
	}

	// 0100007F:1538 -> 127.0.0.1:5432 (little-endian words), known service.
	if got := conns[1]; got.LocalAddr != "127.0.0.1" || got.LocalPort != 5432 {
		t.Errorf("row 1 decoded wrong: %+v", got)
	}
	if svc := conns[1].Service(); svc != "postgres" {
		t.Errorf("port 5432 should be named postgres, got %q", svc)
	}
	if conns[1].UID != "1000" {
		t.Errorf("uid not captured: %+v", conns[1])
	}

	// 1100A8C0:C1B0 -> 192.168.0.17:49584 established to 192.168.2.15:443.
	if got := conns[2]; got.LocalAddr != "192.168.0.17" || got.RemoteAddr != "192.168.2.15" ||
		got.RemotePort != 443 || got.State != "ESTABLISHED" {
		t.Errorf("row 2 decoded wrong: %+v", got)
	}
	if svc := conns[2].Service(); svc != "https" {
		t.Errorf("peer port 443 should be named https, got %q", svc)
	}
	if conns[3].State != "TIME_WAIT" {
		t.Errorf("state 06 must be TIME_WAIT, got %q", conns[3].State)
	}

	// No raw hex may survive into the rendered row.
	for _, c := range conns {
		line := c.Line()
		for _, hexish := range []string{"4EA0", "0100007F", "1100A8C0", "00000000:0000"} {
			if strings.Contains(line, hexish) {
				t.Errorf("rendered row still contains raw hex %q: %s", hexish, line)
			}
		}
	}
}

func TestParseProcNetTCP_IPv6AndProtoDetection(t *testing.T) {
	conns := ParseProcNetTCP(procNetTCP6Sample, "")
	if len(conns) != 1 {
		t.Fatalf("expected 1 socket, got %d", len(conns))
	}
	c := conns[0]
	if c.Proto != "tcp6" {
		t.Errorf("32-hex-char addresses are tcp6, got %q", c.Proto)
	}
	if c.LocalAddr != "::" || c.LocalPort != 8080 {
		t.Errorf("IPv6 wildcard decoded wrong: %+v", c)
	}
	if got := c.Local(); got != "[::]:8080" {
		t.Errorf("IPv6 endpoint should be bracketed, got %q", got)
	}
}

func TestParseProcNetTCP_IgnoresHeaderAndGarbage(t *testing.T) {
	if got := ParseProcNetTCP("", "tcp"); len(got) != 0 {
		t.Errorf("empty input must yield no sockets, got %d", len(got))
	}
	junk := "not a table\nsl local_address rem_address\n   9: zzzz:zz zzzz:zz 0A x x x x x x x\n"
	if got := ParseProcNetTCP(junk, "tcp"); len(got) != 0 {
		t.Errorf("malformed rows must be skipped, got %+v", got)
	}
}

func TestTCPStateNameAndPortService(t *testing.T) {
	for hexState, want := range map[string]string{"0A": "LISTEN", "01": "ESTABLISHED", "06": "TIME_WAIT", "08": "CLOSE_WAIT"} {
		if got := tcpStateName(hexState); got != want {
			t.Errorf("state %s => %q, want %q", hexState, got, want)
		}
	}
	if got := tcpStateName("FF"); !strings.Contains(got, "UNKNOWN") {
		t.Errorf("unknown state should be reported, got %q", got)
	}
	for port, want := range map[int]string{80: "http", 443: "https", 5432: "postgres", 6379: "redis", 27017: "mongodb"} {
		if got := portService(port); got != want {
			t.Errorf("port %d => %q, want %q", port, got, want)
		}
	}
	if got := portService(54321); got != "" {
		t.Errorf("unknown port must have no service name, got %q", got)
	}
}

func TestFilterNetConns_ByStatePortAndAddress(t *testing.T) {
	conns := ParseProcNetTCP(procNetTCPSample, "tcp")

	if got := FilterNetConns(conns, ""); len(got) != len(conns) {
		t.Errorf("an empty filter keeps everything, got %d", len(got))
	}
	listening := FilterNetConns(conns, "state:listen")
	if len(listening) != 2 {
		t.Fatalf("expected 2 listeners, got %d", len(listening))
	}
	for _, c := range listening {
		if c.State != "LISTEN" {
			t.Errorf("state filter leaked %q", c.State)
		}
	}
	if got := FilterNetConns(conns, "port:5432"); len(got) != 1 || got[0].LocalPort != 5432 {
		t.Errorf("port filter failed: %+v", got)
	}
	if got := FilterNetConns(conns, "addr:192.168"); len(got) != 1 || got[0].LocalAddr != "192.168.0.17" {
		t.Errorf("address filter failed: %+v", got)
	}
	// Terms are ANDed.
	if got := FilterNetConns(conns, "state:listen addr:127.0.0.1"); len(got) != 1 {
		t.Errorf("combined filter failed: %+v", got)
	}
	// A bare term matches the rendered row (service names included).
	if got := FilterNetConns(conns, "postgres"); len(got) != 1 {
		t.Errorf("substring filter failed: %+v", got)
	}
	if got := FilterNetConns(conns, "state:listen port:9999"); len(got) != 0 {
		t.Errorf("contradictory filter must match nothing, got %+v", got)
	}
}

func TestSearchAndSortNetConns(t *testing.T) {
	conns := ParseProcNetTCP(procNetTCPSample, "tcp")
	SortNetConns(conns)
	if conns[0].State != "LISTEN" || conns[1].State != "LISTEN" {
		t.Errorf("listeners must sort first: %+v", conns)
	}
	if conns[0].LocalPort > conns[1].LocalPort {
		t.Errorf("listeners must sort by port: %d then %d", conns[0].LocalPort, conns[1].LocalPort)
	}
	hits := SearchNetConns(conns, "https")
	if len(hits) != 1 {
		t.Errorf("expected one https hit, got %v", hits)
	}
	if got := SearchNetConns(conns, ""); got != nil {
		t.Errorf("an empty query has no hits, got %v", got)
	}
	if got := SearchNetConns(conns, "nothing-here"); len(got) != 0 {
		t.Errorf("expected no hits, got %v", got)
	}
}

func TestNetConn_ParsingEdgeCases(t *testing.T) {
	t.Run("malformed hex address", func(t *testing.T) {
		input := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:4EA0 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 15347 1 0000000000000000 100 0 0 10 0
   1: GARBAGE:1234 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 15348 1 0000000000000000 100 0 0 10 0
`
		conns := ParseProcNetTCP(input, "tcp")
		if len(conns) != 1 {
			t.Errorf("malformed hex address should be skipped, got %d conns", len(conns))
		}
		if conns[0].LocalPort != 20128 {
			t.Errorf("valid conn should still parse: %+v", conns[0])
		}
	})

	t.Run("malformed port hex", func(t *testing.T) {
		input := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:ZZZZ 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 15347 1 0000000000000000 100 0 0 10 0
`
		conns := ParseProcNetTCP(input, "tcp")
		if len(conns) != 0 {
			t.Errorf("malformed port hex should yield no conns, got %d", len(conns))
		}
	})

	t.Run("IPv6 with different lengths", func(t *testing.T) {
		input := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 40122 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000000000000:1F91 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 40123 1 0000000000000000 100 0 0 10 0
`
		conns := ParseProcNetTCP(input, "")
		if len(conns) != 2 {
			t.Errorf("expected 2 IPv6 conns, got %d", len(conns))
		}
		for _, c := range conns {
			if c.Proto != "tcp6" {
				t.Errorf("32-char hex should be tcp6, got %q", c.Proto)
			}
			if c.LocalAddr != "::" {
				t.Errorf("IPv6 wildcard should be ::, got %q", c.LocalAddr)
			}
		}
	})

	t.Run("unknown TCP state", func(t *testing.T) {
		input := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:4EA0 00000000:0000 FF 00000000:00000000 00:00000000 00000000     0        0 15347 1 0000000000000000 100 0 0 10 0
`
		conns := ParseProcNetTCP(input, "tcp")
		if len(conns) != 1 {
			t.Fatalf("expected 1 conn, got %d", len(conns))
		}
		if !strings.Contains(conns[0].State, "UNKNOWN") {
			t.Errorf("unknown state should be reported as UNKNOWN, got %q", conns[0].State)
		}
	})

	t.Run("missing inode field", func(t *testing.T) {
		// With only 10 fields, the 10th (index 9) is treated as inode
		input := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:4EA0 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0       0
`
		conns := ParseProcNetTCP(input, "tcp")
		if len(conns) != 1 {
			t.Fatalf("expected 1 conn, got %d", len(conns))
		}
		if conns[0].Inode != "0" {
			t.Errorf("10th field becomes inode, got %q", conns[0].Inode)
		}
	})

	t.Run("extra fields preserved", func(t *testing.T) {
		input := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:4EA0 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 15347 1 0000000000000000 100 0 0 10 0
`
		conns := ParseProcNetTCP(input, "tcp")
		if len(conns) != 1 {
			t.Fatalf("expected 1 conn, got %d", len(conns))
		}
		if conns[0].Inode != "15347" {
			t.Errorf("inode should be captured, got %q", conns[0].Inode)
		}
		if conns[0].UID != "0" {
			t.Errorf("uid should be captured, got %q", conns[0].UID)
		}
	})

	t.Run("proto override", func(t *testing.T) {
		conns := ParseProcNetTCP(procNetTCPSample, "tcp6")
		for _, c := range conns {
			if c.Proto != "tcp6" {
				t.Errorf("explicit proto should override, got %q", c.Proto)
			}
		}
	})

	t.Run("empty and whitespace lines", func(t *testing.T) {
		input := "\n   \n" + procNetTCPSample + "\n\n"
		conns := ParseProcNetTCP(input, "tcp")
		if len(conns) != 4 {
			t.Errorf("empty/whitespace lines should be ignored, got %d conns", len(conns))
		}
	})

	t.Run("decodeHexIP edge cases", func(t *testing.T) {
		tests := []struct {
			input    string
			expected string
			valid    bool
		}{
			{"00000000", "0.0.0.0", true},
			{"0100007F", "127.0.0.1", true},
			{"00000000000000000000000000000000", "::", true},
			{"20010DB8000000000000000000000001", "b80d:120::100:0", true}, // kernel little-endian 32-bit words
			{"", "", false},
			{"123", "", false},
			{"123456789", "", false},
			{"GGGGGGGG", "", false},
			{"0000000000000000", "", false},
		}
		for _, tt := range tests {
			ip, ok := decodeHexIP(tt.input)
			if ok != tt.valid {
				t.Errorf("decodeHexIP(%q) ok=%v, want %v", tt.input, ok, tt.valid)
			}
			if ok && ip != tt.expected {
				t.Errorf("decodeHexIP(%q) = %q, want %q", tt.input, ip, tt.expected)
			}
		}
	})

	t.Run("parseHexAddr edge cases", func(t *testing.T) {
		tests := []struct {
			input    string
			ip       string
			port     int
			valid    bool
		}{
			{"00000000:4EA0", "0.0.0.0", 20128, true},
			{"0100007F:1538", "127.0.0.1", 5432, true},
			{"00000000000000000000000000000000:1F90", "::", 8080, true},
			{"noport", "", 0, false},
			{"00000000:ZZZZ", "", 0, false},
			{"INVALID:1234", "", 0, false},
			{"", "", 0, false},
		}
		for _, tt := range tests {
			ip, port, ok := parseHexAddr(tt.input)
			if ok != tt.valid {
				t.Errorf("parseHexAddr(%q) ok=%v, want %v", tt.input, ok, tt.valid)
			}
			if ok {
				if ip != tt.ip {
					t.Errorf("parseHexAddr(%q) ip=%q, want %q", tt.input, ip, tt.ip)
				}
				if port != tt.port {
					t.Errorf("parseHexAddr(%q) port=%d, want %d", tt.input, port, tt.port)
				}
			}
		}
	})

	t.Run("tcpStateName case insensitivity", func(t *testing.T) {
		if tcpStateName("0a") != "LISTEN" {
			t.Error("lowercase state should work")
		}
		if tcpStateName(" 0A ") != "LISTEN" {
			t.Error("whitespace should be trimmed")
		}
	})

	t.Run("Service() fallback chain", func(t *testing.T) {
		c := NetConn{State: "LISTEN", LocalPort: 9999, RemotePort: 80}
		if c.Service() != "" {
			t.Errorf("unknown listen port should return empty, got %q", c.Service())
		}
		c = NetConn{State: "ESTABLISHED", LocalPort: 9999, RemotePort: 80}
		if c.Service() != "http" {
			t.Errorf("established should use remote port service, got %q", c.Service())
		}
		c = NetConn{State: "ESTABLISHED", LocalPort: 80, RemotePort: 9999}
		if c.Service() != "http" {
			t.Errorf("established should fallback to local port service, got %q", c.Service())
		}
		c = NetConn{State: "ESTABLISHED", LocalPort: 9999, RemotePort: 9998}
		if c.Service() != "" {
			t.Errorf("both unknown should return empty, got %q", c.Service())
		}
	})
}
