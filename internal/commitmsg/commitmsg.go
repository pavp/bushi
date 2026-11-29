// Package commitmsg reads commit messages.
package commitmsg

import "regexp"

var conventional = regexp.MustCompile(`^[a-z]+(?:\([^()\s]+\))?!?: \S`)

// Conventional reports whether subject is a Conventional Commit subject: type(scope)!: description.
func Conventional(subject string) bool { return conventional.MatchString(subject) }
