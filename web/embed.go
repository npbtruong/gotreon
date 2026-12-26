// Package web embeds templates, translations and static assets in the binary.
package web

import "embed"

//go:embed templates static locales
var Files embed.FS
