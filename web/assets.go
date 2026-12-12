package web

import "embed"

// Assets contains the frontend files embedded into the application binary.
//
//go:embed all:*
var Assets embed.FS
