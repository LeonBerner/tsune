package contract

import "strings"

const remoteRefs = "refs/remotes/"

// DefaultBaseRef is the remote tracking ref used when a job targets the
// repository's default branch. It is a full name, because git takes a tag before
// a branch of the same short name.
const DefaultBaseRef = remoteRefs + "origin/HEAD"

// BaseRef returns the remote tracking ref for baseBranch, or DefaultBaseRef when
// baseBranch is empty.
func BaseRef(baseBranch string) string {
	if baseBranch == "" {
		return DefaultBaseRef
	}
	return remoteRefs + "origin/" + baseBranch
}

// ShownRef is the short name of ref, for a message that a person reads.
func ShownRef(ref string) string { return strings.TrimPrefix(ref, remoteRefs) }
