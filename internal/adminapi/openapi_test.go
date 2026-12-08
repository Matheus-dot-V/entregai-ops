package adminapi

import (
	"bytes"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"deliverybot/api"
)

// routesFromServer le as rotas registradas no mux a partir do codigo-fonte.
func routesFromServer(t *testing.T) map[string]bool {
	t.Helper()
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatalf("ler server.go: %v", err)
	}
	re := regexp.MustCompile(`"([A-Z]+) (/[^"]+)"`)
	out := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		method, path := m[1], m[2]
		if strings.HasPrefix(path, "/admin") || path == "/healthz" || path == "/readyz" || path == "/version" {
			continue
		}
		out[method+" "+path] = true
	}
	return out
}

// documentedRoutes le caminhos e metodos do openapi.yaml embutido.
func documentedRoutes(t *testing.T) map[string]bool {
	t.Helper()
	lines := strings.Split(string(api.OpenAPI()), "\n")
	out := map[string]bool{}
	inPaths := false
	current := ""
	for _, line := range lines {
		if strings.HasPrefix(line, "paths:") {
			inPaths = true
			continue
		}
		if inPaths && len(line) > 0 && line[0] != ' ' {
			break
		}
		if !inPaths {
			continue
		}
		if strings.HasPrefix(line, "  /") && strings.HasSuffix(strings.TrimSpace(line), ":") {
			current = strings.TrimSuffix(strings.TrimSpace(line), ":")
			continue
		}
		if current == "" {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "      ") {
			switch trimmed {
			case "get:", "post:", "put:", "patch:", "delete:", "head:", "options:":
				out[strings.ToUpper(strings.TrimSuffix(trimmed, ":"))+" "+current] = true
			}
		}
		if strings.HasPrefix(line, "  /") {
			current = strings.TrimSuffix(strings.TrimSpace(line), ":")
		}
	}
	return out
}

func TestOpenAPIDocumentsEveryAdminRoute(t *testing.T) {
	registered := routesFromServer(t)
	documented := documentedRoutes(t)
	if len(registered) == 0 {
		t.Fatal("nenhuma rota encontrada em server.go")
	}
	var missing []string
	for route := range registered {
		if !documented[route] {
			missing = append(missing, route)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("rotas sem documentacao no OpenAPI: %v", missing)
	}
}

func TestOpenAPIHasCoreContracts(t *testing.T) {
	spec := string(api.OpenAPI())
	for _, want := range []string{
		"openapi: 3.1.0",
		"#/components/schemas/Error",
		"#/components/schemas/Order",
		"#/components/schemas/Payment",
		"#/components/parameters/CSRF",
		"#/components/parameters/Idempotency",
		"text/event-stream",
		"awaiting_payment",
		"paid_confirmed",
		"Idempotency-Replayed",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("OpenAPI sem %q", want)
		}
	}
	if bytes.Contains(api.OpenAPI(), []byte("html/template")) {
		t.Error("OpenAPI nao deve mencionar templates HTML")
	}
}
