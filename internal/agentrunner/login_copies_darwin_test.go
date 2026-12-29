package agentrunner

import (
	"io"
	"testing"
)

func TestTheRunnerCopiesNoLoginThatHasTwoNamesOnTheDisk(t *testing.T) {
	const composed, decomposed = "Caf\u00e9", "Cafe\u0301"
	for name, test := range map[string]struct{ copied, write string }{
		"the same path":        {composed, decomposed},
		"the other way around": {decomposed, composed},
		"a path in the folder": {composed + "/skills", decomposed},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProtectedHome(t)
			settings := p.settings(Sandbox{Write: []string{p.path(test.write)}})
			settings.Login = Login{Enabled: true, Copy: []string{test.copied}}
			for start := range 2 {
				local, err := NewLocal(settings, io.Discard)
				if err == nil {
					local.Close()
					t.Errorf("start %d: the runner started with login.copy: [%s]", start, test.copied)
				}
			}
		})
	}
}
