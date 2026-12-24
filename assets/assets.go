// Package assets embeds static application assets such as the app icon.
package assets

import _ "embed"

// IconPNG is the 1024x1024 PNG application icon.
//
//go:embed icon.png
var IconPNG []byte
