package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LeonBerner/tsune/internal/apidoc"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	apiCallExample = `  curl -H "Authorization: Bearer $TSUNE_TOKEN" -H "Content-Type: application/json" ` +
		`-d '{"jobId": "j_5be2d863b6ca1daf"}' "$TSUNE_URL/api/tsune.v1.JobService/GetJob"`

	summaryColumn = "WHAT IT DOES"
	apiIndent     = "  "
)

func newAPICommand(options *commandOptions) *cobra.Command {
	group := newGroup("api", "Describe the API, for a script that calls it",
		"Describe the methods of the API and their messages, for a script that calls a control plane. "+
			"The text is in this program, so these commands need no control plane, no token and no settings. "+
			"The API revision says which API this program knows. A control plane of another version can have another one.")
	group.Example = "Call a method with curl. The list of processes can then show the token to other users of the machine:\n\n" + apiCallExample
	group.AddCommand(newAPIListCommand(options), newAPIDescribeCommand(options))
	return group
}

type apiMethods struct {
	APIRevision int32           `json:"apiRevision"`
	Methods     []apidoc.Method `json:"methods"`
}

type apiDescription struct {
	APIRevision int32 `json:"apiRevision"`
	apidoc.API
}

func newAPIListCommand(options *commandOptions) *cobra.Command {
	var asJSON bool
	command := &cobra.Command{
		Use:   "list",
		Short: "List the methods of the API",
		Long: "List each method of the API. ACCESS is the least access that the token needs. FORGE is the permission that its owner needs on the repository, on the forge. " +
			"To read what the values mean, use tsune api describe Access and tsune api describe ForgePermission.",
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			api, err := apidoc.Read()
			if err != nil {
				return err
			}
			return printAnswer(options.stdout, asJSON, apiMethods{clientRevision.Revision, api.Methods}, func(out io.Writer) {
				printAPIRevision(out)
				printMethods(out, api.Methods, terminalColumns(options.stdout, 0))
			})
		},
	}
	addJSONFlag(command, &asJSON)
	return command
}

func newAPIDescribeCommand(options *commandOptions) *cobra.Command {
	var asJSON bool
	command := &cobra.Command{
		Use:   "describe <name>",
		Short: "Describe a method, a message or an enum of the API",
		Long: "Describe a method with its request and its response, or a service, a message or an enum. " +
			"The package can be left out, and also the service of a method. A field has the name that it has in JSON. " +
			"In JSON, a google.protobuf.Timestamp is a time such as \"2026-12-01T09:20:00Z\", a Duration is a number of seconds such as \"90s\", " +
			"and a FieldMask is names of fields such as \"home,autoMerge\". An int64 is a string, and bytes are in base64.",
		Example: "  tsune api describe JobService.GetJob\n  tsune api describe GetJob\n  tsune api describe JobState",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 || args[0] == "" {
				return wrongUse(errors.New("name one method, message or enum: tsune api describe <name>"))
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			api, err := apidoc.Read()
			if err != nil {
				return err
			}
			name, err := onlyName(api, args[0])
			if err != nil {
				return err
			}
			described := api.Only(name)
			return printAnswer(options.stdout, asJSON, apiDescription{clientRevision.Revision, described}, func(out io.Writer) {
				printAPIRevision(out)
				apiSheet{out, terminalColumns(options.stdout, usualColumns)}.describe(described)
			})
		},
	}
	addJSONFlag(command, &asJSON)
	return command
}

func onlyName(api apidoc.API, asked string) (string, error) {
	switch names := api.Find(asked); len(names) {
	case 0:
		said := fmt.Sprintf("the API has no method, message or enum %q", asked)
		if near := api.Near(asked); len(near) > 0 {
			said += ". Near names: " + strings.Join(near, ", ")
		}
		return "", &failure{kind: notFound, err: errors.New(said + ". To see each method, use tsune api list")}
	case 1:
		return names[0], nil
	default:
		return "", wrongUse(fmt.Errorf("%q names %d things. Use one of these names:\n  %s", asked, len(names), strings.Join(names, "\n  ")))
	}
}

func printAPIRevision(out io.Writer) {
	fmt.Fprintf(out, "API revision %d\n\n", clientRevision.Revision)
}

func accessWord(method apidoc.Method) string {
	return strings.ToLower(strings.TrimPrefix(method.Access, "ACCESS_"))
}

func forgeWord(method apidoc.Method) string {
	word := strings.ToLower(strings.TrimPrefix(method.ForgePermission, "FORGE_PERMISSION_"))
	return strings.ReplaceAll(word, "_", " ")
}

func printMethods(out io.Writer, methods []apidoc.Method, terminal int) {
	table := termtext.Table{
		Columns: []termtext.Column{
			{Name: "METHOD", Cells: []string{"METHOD"}}, {Name: "ACCESS", Cells: []string{"ACCESS"}},
			{Name: "FORGE", Cells: []string{"FORGE"}}, {Name: summaryColumn, Cells: []string{summaryColumn}},
		},
		Cut: summaryColumn, AtLeast: len(summaryColumn), LeftOut: []string{"FORGE", "ACCESS"}, Terminal: terminal,
	}
	for _, method := range methods {
		forge := forgeWord(method)
		if forge == "not needed" {
			forge = "-"
		}
		for i, cell := range []string{apidoc.ShortName(method.Name), accessWord(method), forge, summaryOf(method)} {
			table.Columns[i].Cells = append(table.Columns[i].Cells, cmp.Or(cell, "-"))
		}
	}
	for _, line := range table.Lines() {
		fmt.Fprintln(out, line)
	}
}

func summaryOf(method apidoc.Method) string {
	line, _, _ := strings.Cut(method.Comment, "\n")
	sentence, _, more := strings.Cut(line, ". ")
	if more {
		sentence += "."
	}
	name := method.Name[strings.LastIndex(method.Name, ".")+1:]
	if verb, named := strings.CutPrefix(sentence, name+" "); named && verb != "" {
		return strings.ToUpper(verb[:1]) + verb[1:]
	}
	return sentence
}

type apiSheet struct {
	out      io.Writer
	terminal int
}

func (s apiSheet) describe(api apidoc.API) {
	if len(api.Services) > 0 {
		s.heading("", api.Services[0].Name, api.Services[0].Comment)
		fmt.Fprintln(s.out)
		printMethods(s.out, api.Methods, s.terminal)
		return
	}
	titles := []string{""}
	for _, method := range api.Methods {
		s.heading("", method.Name, method.Comment)
		response := "Response: "
		if method.Stream {
			response = "Response, as a stream: "
		}
		titles = []string{"Request: ", response}
		fmt.Fprintf(s.out, "\n  Access:           %s\n  Forge permission: %s\n  Path:             %s\n\n", accessWord(method), forgeWord(method), method.Path)
	}
	for i, message := range api.Messages {
		if i > 0 {
			fmt.Fprintln(s.out)
		}
		s.message(titles[i], message)
	}
	for _, enum := range api.Enums {
		s.heading("", enum.Name, enum.Comment)
		for _, value := range enum.Values {
			fmt.Fprintf(s.out, "\n  %s = %d\n", value.Name, value.Number)
			s.text(2, value.Comment)
		}
	}
}

func (s apiSheet) message(title string, message apidoc.Message) {
	s.heading(title, message.Name, message.Comment)
	for _, oneof := range message.Oneofs {
		s.text(1, "At most one of "+strings.Join(oneof.Fields, ", ")+": "+oneof.Comment)
	}
	for _, field := range message.Fields {
		kind := apidoc.ShortName(field.Type)
		switch {
		case field.Repeated:
			kind = "repeated " + kind
		case field.Optional:
			kind = "optional " + kind
		}
		fmt.Fprintf(s.out, "\n  %s  %s\n", field.Name, kind)
		s.text(2, field.Comment)
	}
}

func (s apiSheet) heading(title, name, comment string) {
	fmt.Fprintln(s.out, title+apidoc.ShortName(name))
	s.text(1, comment)
}

func (s apiSheet) text(depth int, text string) {
	if text == "" {
		return
	}
	indent := strings.Repeat(apiIndent, depth)
	for line := range strings.SplitSeq(text, "\n") {
		lines := []string{line}
		if s.terminal > 0 {
			lines = termtext.Wrap(line, max(s.terminal-len(indent), minWrappedText))
		}
		for _, part := range lines {
			fmt.Fprintln(s.out, strings.TrimRight(indent+part, " "))
		}
	}
}
