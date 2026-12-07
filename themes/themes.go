// Package themes holds the colour themes built into simstim. See
// docs/THEMES.md for the format and CREDITS.md for their authors.
package themes

import "embed"

// FS holds one <name>.toml file per theme.
//
//go:embed *.toml
var FS embed.FS
