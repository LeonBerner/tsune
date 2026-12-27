package runner

import "context"

func (s *prefixSandbox) WrapStep(_ context.Context, command []string) ([]string, error) {
	return s.Wrap(command), nil
}

func (e *effects) WrapStep(_ context.Context, command []string) ([]string, error) {
	return e.Wrap(command), nil
}
