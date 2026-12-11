package web

import (
	"io/fs"
	"testing"
)

func TestEmbeddedTestDashboard(t *testing.T) {
	for _, name := range []string{"testes.html", "assets/page-tests.js"} {
		if _, err := fs.Stat(FS(), name); err != nil {
			t.Fatalf("arquivo embutido %q: %v", name, err)
		}
	}
}

func TestEmbeddedAttendanceDashboard(t *testing.T) {
	for _, name := range []string{"atendimento.html", "assets/page-atendimento.js"} {
		if _, err := fs.Stat(FS(), name); err != nil {
			t.Fatalf("arquivo embutido %q: %v", name, err)
		}
	}
}
