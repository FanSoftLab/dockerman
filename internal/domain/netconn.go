// netconn.go — human-readable TCP socket tables.
//
// Containers rarely ship `ss`/`netstat`, so the socket list is read straight
// from /proc/net/tcp (+ /proc/net/tcp6) and decoded here instead of being
// dumped raw. The kernel writes those tables as little-endian hex words, which
// is unreadable in a UI: this file turns each row into a dotted-decimal
// address, a named TCP state and (where known) a service name.

package domain

import (
	"encoding/hex"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
)

// NetConn is one decoded row of a kernel TCP socket table.
type NetConn struct {
	Proto      string // "tcp" or "tcp6"
	LocalAddr  string // dotted-decimal / IPv6 literal
	LocalPort  int
	RemoteAddr string
	RemotePort int
	State      string // LISTEN, ESTABLISHED, TIME_WAIT, ...
	UID        string
	Inode      string
}

// tcpStates maps the two-hex-digit `st` column of /proc/net/tcp to the state
// names people actually recognise.
var tcpStates = map[string]string{
	"01": "ESTABLISHED",
	"02": "SYN_SENT",
	"03": "SYN_RECV",
	"04": "FIN_WAIT1",
	"05": "FIN_WAIT2",
	"06": "TIME_WAIT",
	"07": "CLOSE",
	"08": "CLOSE_WAIT",
	"09": "LAST_ACK",
	"0A": "LISTEN",
	"0B": "CLOSING",
	"0C": "NEW_SYN_RECV",
}

// tcpStateName resolves the hex state column to a word. Unknown values are
// reported as UNKNOWN(xx) rather than silently dropped.
func tcpStateName(h string) string {
	if s, ok := tcpStates[strings.ToUpper(strings.TrimSpace(h))]; ok {
		return s
	}
	return "UNKNOWN(" + strings.TrimSpace(h) + ")"
}

// wellKnownPorts labels the ports that show up in container work, so a socket
// list reads "5432 postgres" instead of a bare number.
var wellKnownPorts = map[int]string{
	20: "ftp-data", 21: "ftp", 22: "ssh", 23: "telnet", 25: "smtp",
	53: "dns", 67: "dhcp", 68: "dhcp", 69: "tftp", 80: "http",
	110: "pop3", 111: "rpcbind", 123: "ntp", 143: "imap", 161: "snmp",
	389: "ldap", 443: "https", 445: "smb", 465: "smtps", 514: "syslog",
	587: "smtp", 636: "ldaps", 873: "rsync", 993: "imaps", 995: "pop3s",
	1080: "socks", 1433: "mssql", 1521: "oracle", 1883: "mqtt",
	2049: "nfs", 2181: "zookeeper", 2375: "docker", 2376: "docker-tls",
	2379: "etcd", 2380: "etcd-peer", 3000: "grafana", 3100: "loki",
	3306: "mysql", 3389: "rdp", 4222: "nats", 4369: "epmd",
	5000: "registry", 5044: "logstash", 5432: "postgres", 5601: "kibana",
	5672: "amqp", 5900: "vnc", 6379: "redis", 6443: "kube-api",
	7000: "cassandra", 8000: "http-alt", 8080: "http-alt", 8081: "http-alt",
	8086: "influxdb", 8125: "statsd", 8200: "vault", 8443: "https-alt",
	8500: "consul", 9000: "php-fpm", 9042: "cassandra", 9090: "prometheus",
	9092: "kafka", 9093: "alertmanager", 9200: "elasticsearch", 9300: "elasticsearch",
	11211: "memcached", 15672: "rabbitmq-ui", 26257: "cockroachdb", 27017: "mongodb",
}

// portService returns the service label for a port, or "" when unknown.
func portService(port int) string {
	return wellKnownPorts[port]
}

// parseHexAddr decodes a "HEXIP:HEXPORT" field of /proc/net/tcp{,6}. The IP
// part is 8 hex chars for IPv4 and 32 for IPv6, stored as little-endian 32-bit
// words.
func parseHexAddr(field string) (string, int, bool) {
	ipHex, portHex, ok := strings.Cut(field, ":")
	if !ok {
		return "", 0, false
	}
	port64, err := strconv.ParseUint(strings.TrimSpace(portHex), 16, 32)
	if err != nil {
		return "", 0, false
	}
	ip, ok := decodeHexIP(strings.TrimSpace(ipHex))
	if !ok {
		return "", 0, false
	}
	return ip, int(port64), true
}

// decodeHexIP converts the kernel's hex IP representation to a printable
// address. Each 32-bit word is byte-swapped (little-endian host order).
func decodeHexIP(h string) (string, bool) {
	if len(h)%8 != 0 || len(h) == 0 || (len(h) != 8 && len(h) != 32) {
		return "", false
	}
	raw, err := hex.DecodeString(h)
	if err != nil {
		return "", false
	}
	for i := 0; i < len(raw); i += 4 {
		raw[i], raw[i+1], raw[i+2], raw[i+3] = raw[i+3], raw[i+2], raw[i+1], raw[i]
	}
	ip := net.IP(raw)
	if v4 := ip.To4(); v4 != nil {
		return v4.String(), true
	}
	return ip.String(), true
}

// ParseProcNetTCP decodes a /proc/net/tcp or /proc/net/tcp6 table. Header and
// malformed lines are skipped, so the two files can be concatenated and passed
// in together. proto labels the rows ("tcp"/"tcp6"); when empty it is derived
// from the address width.
func ParseProcNetTCP(content, proto string) []NetConn {
	var out []NetConn
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		// sl local rem st tx:rx tr tm->when retrnsmt uid timeout inode
		if len(fields) < 10 || !strings.HasSuffix(fields[0], ":") {
			continue
		}
		localIP, localPort, ok := parseHexAddr(fields[1])
		if !ok {
			continue
		}
		remoteIP, remotePort, ok := parseHexAddr(fields[2])
		if !ok {
			continue
		}
		p := proto
		if p == "" {
			if len(strings.SplitN(fields[1], ":", 2)[0]) > 8 {
				p = "tcp6"
			} else {
				p = "tcp"
			}
		}
		c := NetConn{
			Proto:      p,
			LocalAddr:  localIP,
			LocalPort:  localPort,
			RemoteAddr: remoteIP,
			RemotePort: remotePort,
			State:      tcpStateName(fields[3]),
			UID:        fields[7],
		}
		if len(fields) > 9 {
			c.Inode = fields[9]
		}
		out = append(out, c)
	}
	return out
}

// SortNetConns orders sockets the way an operator reads them: listeners first,
// then by port and peer, so the list is stable between refreshes.
func SortNetConns(conns []NetConn) {
	sort.SliceStable(conns, func(i, j int) bool {
		a, b := conns[i], conns[j]
		if (a.State == "LISTEN") != (b.State == "LISTEN") {
			return a.State == "LISTEN"
		}
		if a.LocalPort != b.LocalPort {
			return a.LocalPort < b.LocalPort
		}
		if a.RemoteAddr != b.RemoteAddr {
			return a.RemoteAddr < b.RemoteAddr
		}
		return a.RemotePort < b.RemotePort
	})
}

// isAnyAddr reports whether the address is the wildcard "no peer" value the
// kernel writes for listening sockets.
func isAnyAddr(ip string) bool {
	return ip == "0.0.0.0" || ip == "::"
}

// Local renders the local endpoint, e.g. "0.0.0.0:8080".
func (c NetConn) Local() string {
	return formatEndpoint(c.LocalAddr, c.LocalPort)
}

// Remote renders the peer endpoint, or "*" for a listening socket that has no
// peer yet.
func (c NetConn) Remote() string {
	if c.RemotePort == 0 && isAnyAddr(c.RemoteAddr) {
		return "*"
	}
	return formatEndpoint(c.RemoteAddr, c.RemotePort)
}

func formatEndpoint(ip string, port int) string {
	if strings.Contains(ip, ":") { // IPv6 literal
		return fmt.Sprintf("[%s]:%d", ip, port)
	}
	return fmt.Sprintf("%s:%d", ip, port)
}

// Service names the protocol behind the socket: the listening port for a
// listener, otherwise the peer's port (the side that identifies the service).
func (c NetConn) Service() string {
	if c.State == "LISTEN" {
		return portService(c.LocalPort)
	}
	if s := portService(c.RemotePort); s != "" {
		return s
	}
	return portService(c.LocalPort)
}

// Line renders one socket as a fixed-width, human-readable row.
func (c NetConn) Line() string {
	svc := c.Service()
	if svc == "" {
		svc = "-"
	}
	uid := c.UID
	if uid == "" {
		uid = "-"
	}
	inode := c.Inode
	if inode == "" {
		inode = "-"
	}
	return fmt.Sprintf("%-12s %-5s %-22s -> %-22s %-11s %-6s %s",
		c.State, c.Proto, truncateString(c.Local(), 22), truncateString(c.Remote(), 22), svc, uid, inode)
}

// netConnHeaderLine is the column header matching NetConn.Line().
func NetConnHeaderLine() string {
	return fmt.Sprintf("%-12s %-5s %-22s    %-22s %-11s %-6s %s",
		"STATE", "PROTO", "LOCAL", "REMOTE", "SERVICE", "UID", "INODE")
}

// MatchNetConn reports whether a socket satisfies a filter expression. Terms
// are space separated and ANDed; each term is either a scoped `key:value`
// selector (state:, port:, addr:, proto:) or a bare substring matched against
// the whole rendered row. Matching is case-insensitive.
func MatchNetConn(c NetConn, filter string) bool {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		return true
	}
	row := strings.ToLower(c.Line())
	for _, term := range strings.Fields(filter) {
		t := strings.ToLower(term)
		key, val, scoped := strings.Cut(t, ":")
		// An IPv6 literal or "addr:port" substring is not a scoped selector.
		if scoped {
			switch key {
			case "state", "st":
				if !strings.Contains(strings.ToLower(c.State), val) {
					return false
				}
				continue
			case "port", "p":
				if !matchPortTerm(c, val) {
					return false
				}
				continue
			case "addr", "ip", "host":
				if !strings.Contains(strings.ToLower(c.LocalAddr), val) &&
					!strings.Contains(strings.ToLower(c.RemoteAddr), val) {
					return false
				}
				continue
			case "proto":
				if !strings.EqualFold(c.Proto, val) {
					return false
				}
				continue
			case "svc", "service":
				if !strings.Contains(strings.ToLower(c.Service()), val) {
					return false
				}
				continue
			}
		}
		if !strings.Contains(row, t) {
			return false
		}
	}
	return true
}

// matchPortTerm matches either endpoint's port, exactly when the term is
// numeric and by substring otherwise.
func matchPortTerm(c NetConn, val string) bool {
	if n, err := strconv.Atoi(val); err == nil {
		return c.LocalPort == n || c.RemotePort == n
	}
	if s := c.Service(); s != "" && strings.Contains(strings.ToLower(s), val) {
		return true
	}
	return strings.Contains(strconv.Itoa(c.LocalPort), val) || strings.Contains(strconv.Itoa(c.RemotePort), val)
}

// FilterNetConns keeps only the sockets matching the filter expression.
func FilterNetConns(conns []NetConn, filter string) []NetConn {
	if strings.TrimSpace(filter) == "" {
		return conns
	}
	out := make([]NetConn, 0, len(conns))
	for _, c := range conns {
		if MatchNetConn(c, filter) {
			out = append(out, c)
		}
	}
	return out
}

// SearchNetConns returns the indexes of the rows containing query (case
// insensitive), used by the `/` prompt and n/N jumping.
func SearchNetConns(conns []NetConn, query string) []int {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil
	}
	var out []int
	for i, c := range conns {
		if strings.Contains(strings.ToLower(c.Line()), query) {
			out = append(out, i)
		}
	}
	return out
}

// netConnStateCycle is the quick state filter rotated by [s]; "" means "all".
var NetConnStateCycle = []string{"", "state:listen", "state:established", "state:time_wait", "state:close"}
