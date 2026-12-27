package tui

import "context"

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
