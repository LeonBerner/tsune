package cli

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type partsLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *partsLog) add(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
}

func (l *partsLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.lines)
}

func TestTheServerAndTheStepsEndTogether(t *testing.T) {
	broken := errors.New("broken")
	for name, test := range map[string]struct {
		stop, serverEnds, stepsEnd bool
		serverErr, stepsErr        error
		want                       []string
	}{
		"a stop ends the steps first, so that the server gets their reports": {
			stop: true,
			want: []string{"steps start", "steps told to stop", "steps end", "server told to stop", "server ends"},
		},
		"steps that end with an error end the server": {
			stepsEnd: true, stepsErr: broken,
			want: []string{"steps start", "steps end", "server told to stop", "server ends"},
		},
		"a server that ends with an error ends the steps": {
			serverEnds: true, serverErr: broken,
			want: []string{"steps start", "server ends", "steps told to stop", "steps end"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			log, started := &partsLog{}, make(chan struct{})
			serve := func(ctx context.Context, ready func()) error {
				ready()
				if test.serverEnds {
					<-started
				} else {
					<-ctx.Done()
					log.add("server told to stop")
				}
				log.add("server ends")
				return test.serverErr
			}
			steps := func(ctx context.Context) error {
				log.add("steps start")
				close(started)
				if test.stop {
					stop()
				}
				if !test.stepsEnd {
					<-ctx.Done()
					log.add("steps told to stop")
					time.Sleep(50 * time.Millisecond)
				}
				log.add("steps end")
				return test.stepsErr
			}

			err := partsEnd(t, ctx, serve, steps)

			if got := log.all(); !slices.Equal(got, test.want) {
				t.Errorf("the order is\n%q, want\n%q", got, test.want)
			}
			if want := errors.Join(test.serverErr, test.stepsErr); (err != nil) != (want != nil) || want != nil && !errors.Is(err, broken) {
				t.Errorf("err = %v, want %v", err, want)
			}
		})
	}
}

func TestNoStepStartsBeforeTheServerIsReady(t *testing.T) {
	broken := errors.New("broken")
	err := partsEnd(t, t.Context(), func(context.Context, func()) error { return broken }, func(context.Context) error {
		t.Error("the steps started for a server that never served")
		return nil
	})
	if !errors.Is(err, broken) {
		t.Errorf("err = %v, want the one of the server", err)
	}
}

func partsEnd(t *testing.T, ctx context.Context, serve func(context.Context, func()) error, steps func(context.Context) error) error {
	t.Helper()
	ended := make(chan error, 1)
	go func() { ended <- runParts(ctx, serve, steps) }()
	select {
	case err := <-ended:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the two parts did not end")
		return nil
	}
}
