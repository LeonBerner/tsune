package contract

import "testing"

func TestBaseRef(t *testing.T) {
	if got := BaseRef(""); got != "refs/remotes/origin/HEAD" {
		t.Fatalf("BaseRef(\"\") = %q, want refs/remotes/origin/HEAD", got)
	}
	if got := BaseRef("develop"); got != "refs/remotes/origin/develop" {
		t.Fatalf("BaseRef(\"develop\") = %q, want refs/remotes/origin/develop", got)
	}
	if got := BaseRef("release/1.2"); got != "refs/remotes/origin/release/1.2" {
		t.Fatalf("BaseRef(\"release/1.2\") = %q, want refs/remotes/origin/release/1.2", got)
	}
}
