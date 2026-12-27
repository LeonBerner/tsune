package tui

import (
	"context"
	"net/url"
	"regexp"
	"strings"
)

// A person can read all of an address of this length before they follow it.
const longestPage = 300

// The address of a pull request needs no other signs, and one with them could hide a part or mean something to a shell.
var signsOfPage = regexp.MustCompile(`^[A-Za-z0-9.:/_~\[\]-]+$`)

// Browser opens a page on the machine where the person sits.
type Browser interface {
	// Open gets the address as the server gave it, and it ends when ctx ends or soon after the start of the browser.
	Open(ctx context.Context, address string) Opening
}

// Opening says what became of a page. Reason says why it is not open, and it is safe to show on a terminal.
type Opening struct {
	Opened bool
	// Unsafe says that nobody may follow the address, so the screen marks it as a text of others.
	Unsafe bool
	Reason string
}

// PageHost decides which address of the server a browser may get, and it names the host that the person goes to.
func PageHost(address string) (host string, opens bool) {
	if len(address) > longestPage || !signsOfPage.MatchString(address) {
		return "", false
	}
	page, err := url.Parse(address)
	if err != nil || page.Scheme != "https" || page.Hostname() == "" || page.User != nil || strings.Trim(page.Path, "/") == "" {
		return "", false
	}
	return page.Host, true
}
