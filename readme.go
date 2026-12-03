// Package inout holds what the app carries from the repository's root: the
// README, which the help page shows.
package inout

import _ "embed"

// Readme is README.md as built into the binary.
//
//go:embed README.md
var Readme string
