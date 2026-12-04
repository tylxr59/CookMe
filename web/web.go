// Package web holds the browser assets and page templates compiled into CookMe.
package web

import "embed"

//go:embed static templates
var FS embed.FS
