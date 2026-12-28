package dsn

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPostgresURLAndRedaction(t *testing.T) {
	for _, address := range []string{
		"postgres://user:secret@db.example.com:5432/tsune?sslmode=require",
		"POSTGRESQL://user:secret@db.example.com/tsune",
		"postgres://user:secret@/tsune?host=/cloudsql/proj:us-central1:inst",
	} {
		if !IsPostgres(address) {
			t.Fatalf("IsPostgres(%q) = false, want true", address)
		}
		redacted := Redact(address)
		if strings.Contains(redacted, "secret") {
			t.Fatalf("Redact(%q) leaked password: %q", address, redacted)
		}
	}
	if IsPostgres("state/jobs.db") || IsPostgres("/var/lib/tsune/jobs.db") {
		t.Fatal("IsPostgres matched sqlite file path")
	}
	if got := Redact("state/jobs.db"); got != "state/jobs.db" {
		t.Fatalf("Redact sqlite path = %q", got)
	}
	malformed := "postgres://user:p@ss%ZZ#word@db.example.com:5432/tsune?password=leak"
	redactedMalformed := Redact(malformed)
	if strings.Contains(redactedMalformed, "p@ss") || strings.Contains(redactedMalformed, "word") || strings.Contains(redactedMalformed, "leak") {
		t.Fatalf("Redact malformed leaked secret: %q", redactedMalformed)
	}
	queryPass := "postgres://user@db.example.com/tsune?password=topsecret&sslmode=require"
	if got := Redact(queryPass); strings.Contains(got, "topsecret") {
		t.Fatalf("Redact query password leaked: %q", got)
	}
	malformedQuery := "postgres://user@db.example.com/tsune?password=secret%ZZ"
	if got := Redact(malformedQuery); strings.Contains(got, "secret") {
		t.Fatalf("Redact malformed query leaked secret: %q", got)
	}
}

func TestTheFilesOfADatabaseBehindALinkAreBesideItsTarget(t *testing.T) {
	folder, elsewhere := t.TempDir(), t.TempDir()
	link, middle, target := filepath.Join(folder, "jobs.db"), filepath.Join(folder, "middle.db"), filepath.Join(elsewhere, "real.db")
	for name, to := range map[string]string{link: "middle.db", middle: target} {
		if err := os.Symlink(to, name); err != nil {
			t.Fatal(err)
		}
	}
	files := Files(link)
	for _, want := range []string{link, target, target + "-wal", target + "-shm", target + "-journal"} {
		if !slices.Contains(files, want) {
			t.Errorf("files = %q, missing %q", files, want)
		}
	}
	if files := Files("postgres://db.example.com/tsune"); files != nil {
		t.Errorf("files = %q for PostgreSQL, want none", files)
	}
}
