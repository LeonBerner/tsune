// Package dsn reads the address of a database: a PostgreSQL URL or the path of a SQLite file.
package dsn

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const maxLinks = 255

func IsPostgres(address string) bool {
	lower := strings.ToLower(strings.TrimSpace(address))
	return strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://")
}

// Redact strips the credentials from a malformed PostgreSQL URL too.
func Redact(address string) string {
	trimmed := strings.TrimSpace(address)
	if !IsPostgres(trimmed) {
		return address
	}
	if parsed, err := url.Parse(trimmed); err == nil {
		if parsed.User != nil {
			if _, hasPass := parsed.User.Password(); hasPass {
				parsed.User = url.UserPassword(parsed.User.Username(), "REDACTED")
			} else if parsed.User.Username() != "" {
				parsed.User = url.User(parsed.User.Username())
			}
		}
		if parsed.RawQuery != "" {
			q, qErr := url.ParseQuery(parsed.RawQuery)
			if qErr != nil {
				parsed.RawQuery = "redacted=true"
			} else if q.Has("password") {
				q.Set("password", "REDACTED")
				parsed.RawQuery = q.Encode()
			}
		}
		return parsed.String()
	}
	// String-level fallback when url.Parse fails, such as on unescaped password characters.
	schemeIdx := strings.Index(trimmed, "://")
	if schemeIdx < 0 {
		return "postgres://<redacted>"
	}
	prefix := trimmed[:schemeIdx+3]
	rest := trimmed[schemeIdx+3:]
	if qIdx := strings.IndexByte(rest, '?'); qIdx >= 0 {
		rest = rest[:qIdx] + "?<redacted>"
	}
	if atIdx := strings.LastIndexByte(rest, '@'); atIdx >= 0 {
		return prefix + "REDACTED@" + rest[atIdx+1:]
	}
	return prefix + "<redacted>"
}

// Files gives each file of a SQLite database, and each link that leads to it. SQLite keeps its other files
// beside the target of a link. For PostgreSQL, it gives the files that can hold a key or a password.
func Files(address string) []string {
	if IsPostgres(address) {
		return postgresFiles(address)
	}
	files, path := []string{address}, address
	for range maxLinks {
		target, err := os.Readlink(path)
		if err != nil {
			break
		}
		if !filepath.IsAbs(target) {
			folder := filepath.Dir(path)
			if resolved, err := filepath.EvalSymlinks(folder); err == nil {
				folder = resolved
			}
			target = filepath.Join(folder, target)
		}
		path = target
		files = append(files, path)
	}
	return append(files, path+"-wal", path+"-shm", path+"-journal")
}

func postgresFiles(address string) []string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return nil
	}
	var files []string
	for _, option := range []struct{ name, variable string }{{"sslkey", "PGSSLKEY"}, {"passfile", "PGPASSFILE"}, {"servicefile", "PGSERVICEFILE"}} {
		path := parsed.Query().Get(option.name)
		if path == "" {
			path = os.Getenv(option.variable)
		}
		if absolute, err := filepath.Abs(path); err == nil && path != "" {
			files = append(files, absolute)
		}
	}
	return files
}
