// Package commitmsg reads commit messages.
package commitmsg

import "regexp"

var conventional = regexp.MustCompile(`^[a-z]+(?:\([^()\s]+\))?!?: \S`)

// StagedFirst opens the reason of the commit hook's deny for staging and committing in one Bash command;
// the trial analyzer counts those denies apart, since they find no fault in the commit itself.
const StagedFirst = "the same Bash command changes the index before it commits"

// Conventional reports whether subject is a Conventional Commit subject: type(scope)!: description.
func Conventional(subject string) bool { return conventional.MatchString(subject) }
