// Package erpdocs embeds the partner-facing ERP API reference page so the
// server can serve it at /documentation. index.html in this folder is the one
// copy of the page; edit it here.
package erpdocs

import (
	_ "embed"
)

// Page is the self-contained HTML reference (inline CSS and JS, Google Fonts).
//
//go:embed index.html
var Page []byte
