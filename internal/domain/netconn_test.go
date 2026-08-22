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
