package cli

import "context"

func runParts(ctx context.Context, serve func(ctx context.Context, ready func()) error, steps func(ctx context.Context) error) error {
	return nil
}
