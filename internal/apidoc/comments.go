package apidoc

import (
	"slices"
	"strings"
	"text/scanner"
)

// commentsOf reads only the // lines directly above a declaration, and TestTheSourcesHaveOnlyCommentsThatTheReaderReads refuses others.
func commentsOf(source string) map[string]string {
	var tokens scanner.Scanner
	tokens.Init(strings.NewReader(source))
	tokens.Mode = scanner.ScanIdents | scanner.ScanInts | scanner.ScanStrings | scanner.ScanComments
	tokens.Error = func(*scanner.Scanner, string) {}

	comments := map[string]string{}
	var scopes, declaration, lines []string
	var comment string
	lastLine := 0
	declare := func() (name string) {
		if len(declaration) > 0 {
			name = nameIn(declaration)
			path := strings.Join(append(slices.Clone(scopes), name), ".")
			// A key inside the value of an option looks like a declaration.
			if comment != "" || comments[path] == "" {
				comments[path] = comment
			}
		}
		declaration = nil
		return name
	}
	for token := tokens.Scan(); token != scanner.EOF; token = tokens.Scan() {
		text, line := tokens.TokenText(), tokens.Position.Line
		if token == scanner.Comment {
			if line != lastLine+1 {
				lines = nil
			}
			lines, lastLine = append(lines, text), line
			continue
		}
		switch text {
		case "{":
			scopes = append(scopes, declare())
		case ";":
			declare()
		case "}":
			scopes = scopes[:len(scopes)-1]
		default:
			if len(declaration) == 0 {
				if line != lastLine+1 {
					lines = nil
				}
				comment, lines = joined(lines), nil
			}
			declaration = append(declaration, text)
		}
	}
	return comments
}

func nameIn(declaration []string) string {
	switch declaration[0] {
	case "service", "rpc", "message", "enum", "oneof":
		return declaration[1]
	}
	return declaration[max(slices.Index(declaration, "=")-1, 0)]
}

func joined(lines []string) string {
	var text strings.Builder
	between := ""
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimPrefix(line, "//"))
		if line == "" {
			between = "\n\n"
			continue
		}
		if between == " " && strings.HasPrefix(line, "- ") {
			between = "\n"
		}
		text.WriteString(between + line)
		between = " "
	}
	return text.String()
}
