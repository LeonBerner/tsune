package ship

import (
	"errors"
	"fmt"
	"strings"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

// AddRoute ends body with the route, or with why route.json is not valid, since
// the route never stops a pull request from opening. With no control directory
// or no route.json, the body stays as it is.
func AddRoute(body, control string) string {
	if control == "" {
		return body
	}
	route, err := contract.ReadRoute(control)
	if errors.Is(err, contract.ErrNoRoute) {
		return body
	}
	section := "## Route\n\n"
	if err != nil {
		section += "route.json is not valid, so this pull request cannot say which playbook ran: " + contract.Note(err) + "\n"
	} else {
		section += formatRoute(route)
	}
	return appendSection(body, section)
}

func formatRoute(route contract.Route) string {
	titles := make([]string, len(route.Principles))
	for i, principle := range route.Principles {
		titles[i] = principle.Title()
	}
	checks := make([]string, len(route.Checks))
	for i, check := range route.Checks {
		checks[i] = codeSpan(check)
	}
	return fmt.Sprintf("Followed the **%s** playbook: %s\n\n- **Principles:** %s\n- **Checks:** %s\n",
		route.Playbook.Title(), route.Reason, listOrNone(titles), listOrNone(checks))
}

func listOrNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}
