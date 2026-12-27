//go:build darwin || linux

package tui

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/terminaltest"
)

type followedServer struct {
	*gateServer
	inboxes chan Inbox
	panics  chan string
}

func (s followedServer) Follow(ctx context.Context, tell func(Inbox)) {
	for {
		select {
		case inbox := <-s.inboxes:
			tell(inbox)
		case text := <-s.panics:
			panic(text)
		case <-ctx.Done():
			return
		}
	}
}

func (s followedServer) Ask(ctx context.Context, job string, decision jobwords.Decision) (Question, NoQuestion) {
	question, none := s.gateServer.Ask(ctx, job, decision)
	if question == nil {
		return nil, none
	}
	return panicsOnSend{question, s.panics}, none
}

type panicsOnSend struct {
	Question
	panics chan string
}

func (q panicsOnSend) Send(ctx context.Context) Answered {
	done := make(chan Answered, 1)
	go func() { done <- q.Question.Send(ctx) }()
	select {
	case answered := <-done:
		return answered
	case text := <-q.panics:
		panic(text)
	}
}

type running struct {
	followedServer
	keys  *io.PipeWriter
	stop  context.CancelFunc
	ended chan error
}

func (r *running) types(text string) {
	_, _ = r.keys.Write([]byte(text))
	synctest.Wait()
}

func (r *running) waits(wait time.Duration) {
	time.Sleep(wait)
	synctest.Wait()
}

func runsAtTheQuestion(t *testing.T, test func(t *testing.T, r *running)) {
	t.Helper()
	person := terminaltest.Sit(t)
	terminaltest.SetSize(t, person.Terminal, 80, 40)
	readSignalsOutsideTheFakeClock(t)
	synctest.Test(t, func(t *testing.T) {
		read, typed := io.Pipe()
		ctx, stop := context.WithCancel(t.Context())
		inbox := readyFor(gateWith(nil))
		server := followedServer{&gateServer{page: inbox.Page.Read, answered: Answered{Outcome: Taken}}, make(chan Inbox), make(chan string)}
		r := &running{server, typed, stop, make(chan error, 1)}
		defer func() {
			stop()
			_ = typed.Close()
			r.waits(time.Hour)
		}()
		go func() { r.ended <- Run(ctx, server, nil, read, person.Terminal, []string{"TERM=xterm-256color"}) }()
		server.inboxes <- inbox
		r.waits(time.Second)
		r.types("\r")
		r.waits(time.Second)
		test(t, r)
	})
}

func (r *running) sends(t *testing.T, key string) {
	t.Helper()
	r.sendTake = 20 * time.Second
	r.types(key)
	r.waits(time.Second)
	r.types("y")
	r.waits(time.Second)
	if len(r.sent) != 1 {
		t.Fatalf("the server gets %v, want one answer", r.sent)
	}
}

func TestAnEndWhileAnAnswerIsOnItsWayNamesTheAnswer(t *testing.T) {
	for name, test := range map[string]struct {
		key      string
		decision jobwords.Decision
		ends     func(r *running)
		panics   string
	}{
		"q":                    {"a", jobwords.Approval, func(r *running) { r.types("q") }, ""},
		"Ctrl+C":               {"d", jobwords.Denial, func(r *running) { r.types("\x03") }, ""},
		"a signal":             {"a", jobwords.Approval, func(r *running) { r.stop() }, ""},
		"a panic in the send":  {"d", jobwords.Denial, func(r *running) { r.panics <- "it broke" }, "it broke"},
		"q after news came in": {"a", jobwords.Approval, func(r *running) { r.inboxes <- inboxOf(letters("B")...); r.waits(time.Second); r.types("q") }, ""},
	} {
		for word, answered := range map[string]Outcome{"not known": NotKnown, "refused": Refused} {
			t.Run(name+", "+word, func(t *testing.T) {
				runsAtTheQuestion(t, func(t *testing.T, r *running) {
					r.answered = Answered{Outcome: answered, Reason: "the call ended"}
					r.sends(t, test.key)
					test.ends(r)
					if r.waits(time.Second); test.panics == "" && r.sending.Err() == nil {
						t.Error("the program ended, and it still sends")
					}
					select {
					case err := <-r.ended:
						open, found := errors.AsType[*Unconfirmed](err)
						if !found || *open != (Unconfirmed{"j_load", test.decision}) {
							t.Errorf("the error is %v, want the answer that nobody confirmed", err)
						}
						broken, panicked := errors.AsType[*Panic](err)
						if panicked != (test.panics != "") || panicked && !strings.Contains(broken.Error(), test.panics) {
							t.Errorf("the error is %v, want the panic %q", err, test.panics)
						}
					default:
						t.Error("the program waits for the answer, want an end at once")
					}
				})
			})
		}
	}
}

func TestAnEndDirectlyAfterAYesNamesNoAnswer(t *testing.T) {
	for name, ends := range map[string]func(r *running){
		"q": func(r *running) { r.types("q") }, "Ctrl+C": func(r *running) { r.types("\x03") }, "a signal": func(r *running) { r.stop() },
		"q in the same write": nil,
	} {
		t.Run(name, func(t *testing.T) {
			runsAtTheQuestion(t, func(t *testing.T, r *running) {
				r.types("a")
				r.waits(time.Second)
				if ends == nil {
					r.types("yq")
				} else {
					r.types("y")
					r.waits(50 * time.Millisecond)
					ends(r)
				}
				r.waits(time.Second)
				select {
				case err := <-r.ended:
					if err != nil || len(r.sent) != 0 || len(r.asks) != 1 {
						t.Errorf("the error is %v, and after the questions %v the server gets %v, want one question and no answer", err, r.asks, r.sent)
					}
				default:
					t.Error("the program does not end at once")
				}
			})
		})
	}
}

func TestATextThatStartsWithAYesSendsNothing(t *testing.T) {
	for name, writes := range map[string][]string{
		"one write": {"yes please\r"}, "a break after the yes": {"y", "es please\r"}, "a break in the yes": {"ye", "s please\r"}, "a break after the word": {"yes", " please\r"},
		"y and Enter": {"y\r"}, "y and Enter in two writes": {"y", "\r"}, "marks behind a yes": {"y\x1b[200~es\x1b[201~"}, "a held y": strings.Split(strings.Repeat("y", 40), ""),
	} {
		for key, decision := range map[string]jobwords.Decision{"a": jobwords.Approval, "d": jobwords.Denial} {
			t.Run(name+" "+key, func(t *testing.T) {
				runsAtTheQuestion(t, func(t *testing.T, r *running) {
					r.types(key)
					r.waits(time.Second)
					for _, text := range writes {
						r.types(text)
						r.waits(20 * time.Millisecond)
					}
					r.waits(5 * time.Second)
					if len(r.sent) != 0 {
						t.Fatalf("the text sends %v", r.sent)
					}
					r.types("y")
					r.waits(time.Second)
					if len(r.sent) != 1 || r.sent[0] != theAnswer(decision) {
						t.Errorf("a yes that stands alone sends %v, want one answer", r.sent)
					}
				})
			})
		}
	}
}

func TestAnEndWithNoAnswerOnItsWayIsNoError(t *testing.T) {
	for name, before := range map[string]func(t *testing.T, r *running){
		"at the question":        func(*testing.T, *running) {},
		"at the confirmation":    func(_ *testing.T, r *running) { r.types("a"); r.waits(time.Second) },
		"during the second read": func(_ *testing.T, r *running) { r.askTakes = time.Minute; r.types("a"); r.waits(time.Second) },
		"after the answer":       func(t *testing.T, r *running) { r.sends(t, "a"); r.waits(time.Minute) },
		"after a lost answer": func(t *testing.T, r *running) {
			r.answered = Answered{Outcome: NotKnown, Reason: "no answer"}
			r.sends(t, "a")
			r.waits(time.Minute)
		},
	} {
		for word, key := range map[string]string{"q": "q", "Ctrl+C": "\x03"} {
			t.Run(name+", "+word, func(t *testing.T) {
				runsAtTheQuestion(t, func(t *testing.T, r *running) {
					before(t, r)
					r.types(key)
					r.waits(time.Second)
					select {
					case err := <-r.ended:
						if err != nil {
							t.Errorf("the error is %v, want none", err)
						}
					default:
						t.Error("the program does not end at once")
					}
					for _, asked := range r.asks {
						if r.waits(time.Second); asked.ctx.Err() == nil && len(r.sent) == 0 {
							t.Error("the program ended, and it still reads the question")
						}
					}
				})
			})
		}
	}
}

func TestATextThatSomebodyPastesSendsNothing(t *testing.T) {
	const marked, end = "\x1b[200~", "\x1b[201~"
	for name, test := range map[string]struct {
		opens string
		paste string
		takes time.Duration
	}{
		"no marks, at the question":              {"", "add this\ry\ryes\ry\n", 0},
		"no marks, and a slow server":            {"", "a y\ry\ry\r", 200 * time.Millisecond},
		"no marks, at the confirmation":          {"a", "say yes\ry\ry\n", 0},
		"no marks, and only breaks before a yes": {"a", "\r\ry\r", 0},
		"marks, at the question":                 {"", marked + "a\ry\r" + end, 0},
		"marks, at the confirmation":             {"a", marked + "y\r" + end, 0},
		"marks, and a yes after them":            {"a", marked + "yes\n" + end + "y", 0},
		"marks, and only a yes":                  {"d", marked + "y" + end, 0},
	} {
		gaps := []time.Duration{0, 20 * time.Millisecond, 250 * time.Millisecond}
		if strings.HasPrefix(test.paste, marked) {
			gaps = gaps[:1]
		}
		for _, gap := range gaps {
			t.Run(name+" "+gap.String(), func(t *testing.T) {
				runsAtTheQuestion(t, func(t *testing.T, r *running) {
					r.askTakes = test.takes
					if test.opens != "" {
						r.types(test.opens)
						r.waits(time.Second)
					}
					if gap == 0 {
						r.types(test.paste)
					} else {
						for _, letter := range test.paste {
							r.types(string(letter))
							r.waits(gap)
						}
					}
					r.waits(5 * time.Second)
					if len(r.sent) != 0 {
						t.Errorf("a paste sends %v", r.sent)
					}
				})
			})
		}
	}
}
