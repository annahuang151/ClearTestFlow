// Package web embeds the built front end (npm run build → dist).
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
