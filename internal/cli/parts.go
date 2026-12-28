package cli

import (
	"context"
	"errors"
	"sync"
)

// runParts starts steps when serve is ready. A stop ends steps first, so that the server still gets the
// reports of their runs.
func runParts(ctx context.Context, serve func(ctx context.Context, ready func()) error, steps func(ctx context.Context) error) error {
	serving, stopServing := context.WithCancel(context.WithoutCancel(ctx))
	defer stopServing()
	ready, served := make(chan struct{}), make(chan error, 1)
	go func() { served <- serve(serving, sync.OnceFunc(func() { close(ready) })) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
		stopServing()
		return <-served
	case <-ready:
	}
	stepping, stopSteps := context.WithCancel(ctx)
	defer stopSteps()
	stepped := make(chan error, 1)
	go func() { stepped <- steps(stepping) }()
	select {
	case err := <-served:
		stopSteps()
		return errors.Join(err, <-stepped)
	case err := <-stepped:
		stopServing()
		return errors.Join(err, <-served)
	}
}
