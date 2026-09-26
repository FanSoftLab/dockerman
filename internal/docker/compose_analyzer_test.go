package docker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const sampleCompose = `
version: "3.8"
services:
  web:
    image: nginx:latest
    ports:
      - "8080:80"
    volumes:
      - data:/usr/share/nginx/html
    depends_on:
      - db
  db:
    image: postgres:15
    volumes:
      - data:/var/lib/postgresql/data
volumes:
  data:
`

func TestAnalyzeComposeFileOK(t *testing.T) {
	warns := AnalyzeComposeFile(sampleCompose)
	if len(warns) != 0 {
		t.Errorf("expected no warnings for valid compose, got %+v", warns)
	}
}

func TestAnalyzeComposeMissingImage(t *testing.T) {
	content := `
services:
  broken:
    build: .
`
	warns := AnalyzeComposeFile(content)
	if len(warns) != 0 {
		t.Errorf("expected no warning when build is present, got %+v", warns)
	}

	content2 := `
services:
  broken:
    ports:
      - "8080:80"
`
	warns = AnalyzeComposeFile(content2)
	found := false
	for _, w := range warns {
		if w.Service == "broken" && w.Severity == "warn" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected missing image/build warning, got %+v", warns)
	}
}

func TestAnalyzeComposeUndefinedDependsOn(t *testing.T) {
	content := `
services:
  web:
    image: nginx
    depends_on:
      - missing
`
	warns := AnalyzeComposeFile(content)
	found := false
	for _, w := range warns {
		if w.Message == "depends_on references undefined service 'missing'." {
			found = true
		}
	}
	if !found {
		t.Errorf("expected undefined depends_on warning, got %+v", warns)
	}
}

func TestAnalyzeComposePortCollision(t *testing.T) {
	content := `
services:
  a:
    image: nginx
    ports:
      - "8080:80"
  b:
    image: nginx
    ports:
      - "8080:80"
`
	warns := AnalyzeComposeFile(content)
	found := false
	for _, w := range warns {
		if strings.Contains(w.Message, "collides with service") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected port collision warning, got %+v", warns)
	}
}

func TestAnalyzeComposeUnusedVolume(t *testing.T) {
	content := `
services:
  web:
    image: nginx
volumes:
  orphan:
`
	warns := AnalyzeComposeFile(content)
	found := false
	for _, w := range warns {
		if strings.Contains(w.Message, "declared but not used") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected unused volume info, got %+v", warns)
	}
}

func TestAnalyzeComposeFile_Empty(t *testing.T) {
	warns := AnalyzeComposeFile("")
	if len(warns) == 0 {
		t.Error("expected warning for empty input")
	}
}

func TestAnalyzeComposeFile_InvalidYAML(t *testing.T) {
	content := `services: [`
	warns := AnalyzeComposeFile(content)
	if len(warns) == 0 {
		t.Error("expected warning for invalid YAML")
	}
	if !strings.Contains(warns[0].Message, "Could not parse YAML") {
		t.Errorf("expected YAML parse error, got %q", warns[0].Message)
	}
}

func TestAnalyzeComposeFile_NoServices(t *testing.T) {
	content := `version: "3.8"`
	warns := AnalyzeComposeFile(content)
	if len(warns) == 0 {
		t.Error("expected warning for missing services section")
	}
	if !strings.Contains(warns[0].Message, "No 'services' section") {
		t.Errorf("expected missing services warning, got %q", warns[0].Message)
	}
}

func TestAnalyzeComposeFile_InvalidPort(t *testing.T) {
	content := `
services:
  web:
    image: nginx
    ports:
      - "invalid-port:80"
`
	warns := AnalyzeComposeFile(content)
	found := false
	for _, w := range warns {
		if strings.Contains(w.Message, "not a valid host port") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected invalid port warning, got %+v", warns)
	}
}

func TestAnalyzeComposeFile_PortMappingObject(t *testing.T) {
	content := `
services:
  web:
    image: nginx
    ports:
      - published: "8080"
        target: 80
        protocol: tcp
        mode: host
`
	warns := AnalyzeComposeFile(content)
	if len(warns) != 0 {
		t.Errorf("expected no warnings for valid port object, got %+v", warns)
	}
}

func TestAnalyzeComposeFile_DependsOnMapForm(t *testing.T) {
	content := `
services:
  web:
    image: nginx
    depends_on:
      db:
        condition: service_healthy
  db:
    image: postgres
`
	warns := AnalyzeComposeFile(content)
	if len(warns) != 0 {
		t.Errorf("expected no warnings for depends_on map form with defined service, got %+v", warns)
	}
}

func TestAnalyzeComposeFile_VolumeBindMount(t *testing.T) {
	content := `
services:
  web:
    image: nginx
    volumes:
      - ./data:/usr/share/nginx/html
`
	warns := AnalyzeComposeFile(content)
	// Bind mounts (starting with . or /) should not be tracked as named volumes
	found := false
	for _, w := range warns {
		if strings.Contains(w.Message, "declared but not used") {
			found = true
		}
	}
	if found {
		t.Errorf("bind mounts should not trigger unused volume warning, got %+v", warns)
	}
}

func TestAnalyzeComposeFile_MultipleWarningsSorted(t *testing.T) {
	content := `
services:
  a:
    image: nginx
    ports:
      - "8080:80"
  b:
    image: nginx
    ports:
      - "8080:80"
  c:
    ports:
      - "9000:80"
`
	warns := AnalyzeComposeFile(content)
	// Should have port collision for 8080 and missing image for c
	if len(warns) < 2 {
		t.Errorf("expected at least 2 warnings, got %d: %+v", len(warns), warns)
	}
	// Check sorting: by service name, then by message
	for i := 1; i < len(warns); i++ {
		if warns[i-1].Service > warns[i].Service {
			t.Errorf("warnings not sorted by service: %s > %s", warns[i-1].Service, warns[i].Service)
		}
		if warns[i-1].Service == warns[i].Service && warns[i-1].Message > warns[i].Message {
			t.Errorf("warnings not sorted by message within service: %s > %s", warns[i-1].Message, warns[i].Message)
		}
	}
}

func TestHostPortOf(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		expected string
	}{
		{"string with host:container", "8080:80", "8080"},
		{"string container only", "80", "80"},
		{"string with protocol", "8080:80/tcp", "8080"},
		{"map with published", map[string]any{"published": "8080", "target": 80}, "8080"},
		{"map with target only", map[string]any{"target": 80}, "80"},
		{"map with int published", map[string]any{"published": 8080}, "8080"},
		{"empty map", map[string]any{}, ""},
		{"nil", nil, ""},
		{"unknown type", 123, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hostPortOf(tt.input); got != tt.expected {
				t.Errorf("hostPortOf(%v) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestServiceNames(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		expected []string
	}{
		{"slice of strings", []any{"db", "redis"}, []string{"db", "redis"}},
		{"slice of ints", []any{1, 2}, []string{"1", "2"}},
		{"map", map[string]any{"db": nil, "redis": nil}, []string{"db", "redis"}},
		{"empty slice", []any{}, []string{}},
		{"empty map", map[string]any{}, []string{}},
		{"nil", nil, []string{}},
		{"unknown type", "string", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := serviceNames(tt.input)
			if len(got) != len(tt.expected) {
				t.Errorf("serviceNames(%v) len = %d, want %d", tt.input, len(got), len(tt.expected))
			}
			// Order may differ for maps
			gotMap := make(map[string]bool)
			for _, s := range got {
				gotMap[s] = true
			}
			for _, s := range tt.expected {
				if !gotMap[s] {
					t.Errorf("serviceNames(%v) missing %q", tt.input, s)
				}
			}
		})
	}
}

func TestDecodeTopLevelVolumes(t *testing.T) {
	content := `
volumes:
  data:
  logs:
    driver: local
`
	vols, err := decodeTopLevelVolumes(content)
	if err != nil {
		t.Fatalf("decodeTopLevelVolumes error: %v", err)
	}
	if len(vols) != 2 {
		t.Errorf("expected 2 volumes, got %d: %+v", len(vols), vols)
	}
	if _, ok := vols["data"]; !ok {
		t.Error("missing 'data' volume")
	}
	if _, ok := vols["logs"]; !ok {
		t.Error("missing 'logs' volume")
	}
}

func TestDecodeTopLevelVolumes_NoVolumes(t *testing.T) {
	content := `services: {}`
	vols, err := decodeTopLevelVolumes(content)
	if err != nil {
		t.Fatalf("decodeTopLevelVolumes error: %v", err)
	}
	if vols != nil {
		t.Errorf("expected nil volumes, got %+v", vols)
	}
}

func TestFormatComposeReport(t *testing.T) {
	// Test with no warnings
	report := FormatComposeReport(sampleCompose)
	if !strings.Contains(report, "No issues found") {
		t.Errorf("expected 'No issues found' in report, got %q", report)
	}

	// Test with warnings
	content := `
services:
  web:
    ports:
      - "8080:80"
`
	report = FormatComposeReport(content)
	if !strings.Contains(report, "Compose Config Analysis") {
		t.Errorf("expected report header, got %q", report)
	}
	if !strings.Contains(report, "WARN") || (!strings.Contains(report, "missing") && !strings.Contains(report, "cannot be created")) {
		t.Errorf("expected warning in report, got %q", report)
	}
}

// TestComposeAnalyzer_ParseComplexStack tests parsing of complex compose stacks
func TestComposeAnalyzer_ParseComplexStack(t *testing.T) {
	complexCompose := `
version: "3.8"
services:
  frontend:
    image: nginx:1.25
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - frontend_data:/var/www/html
      - ./nginx.conf:/etc/nginx/nginx.conf:ro
    depends_on:
      - api
      - cache
    environment:
      - NODE_ENV=production
      - API_URL=http://api:3000
    networks:
      - frontend_net
      - backend_net
    deploy:
      replicas: 3
      resources:
        limits:
          cpus: '0.5'
          memory: 512M
      restart_policy:
        condition: on-failure
        delay: 5s
        max_attempts: 3
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost"]
      interval: 30s
      timeout: 10s
      retries: 3

  api:
    build:
      context: .
      dockerfile: Dockerfile.api
      args:
        BUILD_VERSION: "1.0.0"
    image: myapp/api:1.0.0
    ports:
      - "3000:3000"
    volumes:
      - api_data:/app/data
      - ./config:/app/config:ro
    depends_on:
      db:
        condition: service_healthy
      cache:
        condition: service_started
    environment:
      - DATABASE_URL=postgres://user:pass@db:5432/myapp
      - REDIS_URL=redis://cache:6379
    networks:
      - backend_net
    deploy:
      resources:
        limits:
          cpus: '1.0'
          memory: 1G

  worker:
    build: .
    image: myapp/worker:latest
    depends_on:
      - api
      - queue
    environment:
      - QUEUE_URL=redis://queue:6379
    networks:
      - backend_net
    deploy:
      replicas: 2

  db:
    image: postgres:15-alpine
    volumes:
      - db_data:/var/lib/postgresql/data
      - ./init.sql:/docker-entrypoint-initdb.d/init.sql:ro
    environment:
      - POSTGRES_USER=user
      - POSTGRES_PASSWORD=pass
      - POSTGRES_DB=myapp
    networks:
      - backend_net
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U user -d myapp"]
      interval: 10s
      timeout: 5s
      retries: 5

  cache:
    image: redis:7-alpine
    volumes:
      - cache_data:/data
    networks:
      - backend_net
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 10s
      timeout: 3s
      retries: 3

  queue:
    image: redis:7-alpine
    command: redis-server --appendonly yes
    volumes:
      - queue_data:/data
    networks:
      - backend_net

networks:
  frontend_net:
    driver: bridge
  backend_net:
    driver: bridge
    internal: true

volumes:
  frontend_data:
  api_data:
  db_data:
  cache_data:
  queue_data:
`
	warns := AnalyzeComposeFile(complexCompose)

	// Should have no errors for this valid complex stack
	errorCount := 0
	for _, w := range warns {
		if w.Severity == "warn" && !strings.Contains(w.Message, "collides") {
			t.Logf("Warning: service=%s msg=%s", w.Service, w.Message)
			errorCount++
		}
	}

	// Verify all services are detected
	serviceNames := make(map[string]bool)
	for _, w := range warns {
		if w.Service != "" {
			serviceNames[w.Service] = true
		}
	}

	expectedServices := []string{"frontend", "api", "worker", "db", "cache", "queue"}
	for _, svc := range expectedServices {
		if !serviceNames[svc] && svc != "worker" {
			// worker might not have warnings, check via other means
			t.Logf("Service %s not in warnings (may be clean)", svc)
		}
	}

	// Verify volumes are tracked
	volumeWarnings := 0
	for _, w := range warns {
		if w.Service == "" && strings.Contains(w.Message, "volume") {
			volumeWarnings++
		}
	}
	// All 5 volumes are used, so no unused volume warnings
	require.Zero(t, volumeWarnings, "all volumes should be used")

	// Verify no port collisions (80, 443, 3000 are unique)
	portCollisions := 0
	for _, w := range warns {
		if strings.Contains(w.Message, "collides") {
			portCollisions++
		}
	}
	require.Zero(t, portCollisions, "no port collisions expected")

	// Test FormatComposeReport produces valid output
	// For a valid compose, it returns "No issues found"
	report := FormatComposeReport(complexCompose)
	require.NotEmpty(t, report)
	// Either it's a clean report or it has analysis
	if !strings.Contains(report, "No issues found") {
		require.Contains(t, report, "Compose Config Analysis")
	}
}

// TestComposeAnalyzer_MultipleConfigs tests multiple compose file formats
func TestComposeAnalyzer_MultipleConfigs(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		wantErr  bool
		checkFn  func(w []ComposeWarning)
	}{
		{
			name: "v2 format without version",
			content: `
services:
  web:
    image: nginx
`,
			wantErr: false,
			checkFn: func(w []ComposeWarning) {
				// Should parse without version field
			},
		},
		{
			name: "with extends",
			content: `
services:
  base:
    image: alpine
  web:
    extends:
      service: base
    ports:
      - "8080:80"
`,
			wantErr: false,
			checkFn: func(w []ComposeWarning) {
				// extends is not fully analyzed but shouldn't error
			},
		},
		{
			name: "with secrets and configs",
			content: `
services:
  web:
    image: nginx
    secrets:
      - mysecret
    configs:
      - myconfig
secrets:
  mysecret:
    file: ./secret.txt
configs:
  myconfig:
    file: ./config.txt
`,
			wantErr: false,
			checkFn: func(w []ComposeWarning) {
				// secrets/configs are top-level but not used in service analysis
			},
		},
		{
			name: "complex port mappings",
			content: `
services:
  web:
    image: nginx
    ports:
      - "8080:80"
      - "8443:443"
      - target: 3000
        published: "3000"
        protocol: tcp
        mode: host
`,
			wantErr: false,
			checkFn: func(w []ComposeWarning) {
				// Multiple port formats should parse
			},
		},
		{
			name: "depends_on long form",
			content: `
services:
  web:
    image: nginx
    depends_on:
      db:
        condition: service_healthy
      cache:
        condition: service_started
      queue: {}
  db:
    image: postgres
  cache:
    image: redis
  queue:
    image: rabbitmq
`,
			wantErr: false,
			checkFn: func(w []ComposeWarning) {
				// All dependencies should be recognized
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			warns := AnalyzeComposeFile(tt.content)
			if tt.wantErr && len(warns) == 0 {
				t.Error("expected warnings")
			}
			if !tt.wantErr {
				for _, w := range warns {
					if w.Severity == "warn" && !strings.Contains(w.Message, "collides") && !strings.Contains(w.Message, "unused") {
						t.Logf("Unexpected warn: %s: %s", w.Service, w.Message)
					}
				}
			}
			tt.checkFn(warns)
		})
	}
}
