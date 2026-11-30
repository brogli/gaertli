package app

import "github.com/wailsapp/wails/v3/pkg/application"

// pageKey is the context key of the browser page a call comes from. The
// server-mode build (the real-backend e2e) serves the app to browser
// pages, which are no windows of the registry's; the registry learns from
// a page's calls which worktree it shows (Registry.showInPage).
type pageKey struct{}

// assetMiddleware wraps every request a page makes. The server-mode build
// also puts the calling page into the request's context under pageKey; in
// the desktop build every window is the registry's.
var assetMiddleware application.Middleware = guardRuntime
