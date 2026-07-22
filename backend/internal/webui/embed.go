package webui

import "embed"

// FS holds the frontend build output embedded at compile time.
// The dist/ directory is populated by the build scripts (start.ps1
// / build-native.sh) which copy frontend/dist/ into here before
// invoking `go build`. When the directory only contains the
// placeholder .gitkeep (i.e. the frontend was never built), the
// embed FS is effectively empty and callers should fall back to
// serving from disk or skip static serving entirely.
//
//go:embed all:dist
var FS embed.FS
