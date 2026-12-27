package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf8"

	"github.com/LeonBerner/tsune/internal/platform/mask"
	"github.com/LeonBerner/tsune/internal/tui"
)

func showsProgram(words []string, stdin, stdout any) bool {
	kind := os.Getenv("TERM")
	return len(words) == 0 && kind != "" && kind != "dumb" && isTerminal(stdin) && isTerminal(stdout)
}

func runProgram(ctx context.Context, options *commandOptions, flags serverFlags) error {
	flags.token = cmp.Or(strings.TrimSpace(flags.token), strings.TrimSpace(os.Getenv(tokenEnv)))
	// Each program that starts from here gets the environment of this process.
	if err := os.Unsetenv(tokenEnv); err != nil {
		return err
	}
	if _, err := findControlPlane(options, flags); kindIs(err, usage) {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGHUP)
	defer stop()
	server := &serverOfPerson{options: options, flags: flags}
	server.token.Store(flags.token)
	err := tui.Run(ctx, server, newBrowser(), options.stdin, options.stdout, os.Environ())
	note := ""
	open, isOpen := errors.AsType[*tui.Unconfirmed](err)
	if isOpen {
		note = notConfirmed(options, flags, open)
	}
	if broken, ok := errors.AsType[*tui.Panic](err); ok {
		if isOpen {
			note = "\n\n" + asSentence(note)
		}
		return &failure{kind: failed, err: fmt.Errorf("the terminal interface broke: %s%s", server.masked(broken.Error()), note)}
	}
	if isOpen {
		return &failure{kind: failed, err: errors.New(note)}
	}
	if ctx.Err() != nil {
		return &failure{kind: interrupted, err: ctx.Err()}
	}
	return err
}

func kindIs(err error, kind failureKind) bool {
	known, ok := errors.AsType[*failure](err)
	return ok && known.kind == kind
}

type serverOfPerson struct {
	options *commandOptions
	flags   serverFlags
	token   atomic.Value

	opens   newest[string]
	gates   newest[gate]
	outputs newest[stepOfRun]
	looks   newest[bool]
}

// newest gives the last value that nobody took yet, and it drops the older ones.
type newest[Value any] struct {
	once  sync.Once
	value chan Value
}

func (n *newest[Value]) values() chan Value {
	n.once.Do(func() { n.value = make(chan Value, 1) })
	return n.value
}

// put has one caller, the goroutine of the screens, so there is always a place after it drops the older value.
func (n *newest[Value]) put(value Value) {
	values := n.values()
	select {
	case <-values:
	default:
	}
	values <- value
}

func (s *serverOfPerson) reason(err error) string {
	return startOfReason(s.masked(errorText(err)))
}

func (s *serverOfPerson) masked(text string) string {
	token, _ := s.token.Load().(string)
	return mask.MaskSecrets(text, token)
}

const (
	mostReason    = 4 << 10
	reasonCutMark = "…"
)

func startOfReason(text string) string {
	if len(text) <= mostReason {
		return text
	}
	end := mostReason - len(reasonCutMark)
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + reasonCutMark
}
