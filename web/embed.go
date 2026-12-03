// Package webassets embeds the observatory's static files so the deployed
// binary has no runtime asset dependency. Fonts are vendored separately under
// static/fonts with their OFL licenses.
package webassets

import "embed"

//go:embed static
var FS embed.FS
