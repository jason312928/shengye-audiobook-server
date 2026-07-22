package api

import (
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"audiobook/backend/internal/security"
	"audiobook/backend/internal/webui"

	"github.com/gin-gonic/gin"
)

// static wires the SPA assets and the catch-all NoRoute handler.
// When StaticDir points to a real directory on disk, assets are
// served from there (the default, developer-friendly mode). When
// StaticDir is empty or the directory does not exist — e.g. a
// standalone binary deployed without the frontend alongside it —
// the handler falls back to the go:embed FS baked into the binary
// at build time (see internal/webui).
func (a *API) static(r *gin.Engine) {
	root := a.App.Config.StaticDir
	if st, e := os.Stat(root); e == nil && st.IsDir() {
		a.serveStaticDir(r, root)
		return
	}
	a.serveEmbedded(r)
}

// serveStaticDir serves SPA assets from a directory on disk.
func (a *API) serveStaticDir(r *gin.Engine, root string) {
	r.GET("/assets/*path", func(c *gin.Context) {
		rel := strings.TrimPrefix(c.Param("path"), "/")
		p, e := security.EnsureWithin(filepath.Join(root, "assets"), filepath.Join(root, "assets", rel))
		if e == nil {
			if st, e := os.Stat(p); e == nil && !st.IsDir() {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
				c.File(p)
				return
			}
		}
		if strings.HasPrefix(rel, "index-") && strings.HasSuffix(rel, ".js") {
			c.Header("Cache-Control", "no-store")
			c.Data(200, "text/javascript", []byte("const u=new URL(location.href);u.searchParams.set('_frontend',Date.now().toString());location.replace(u);"))
			return
		}
		c.Header("Cache-Control", "no-store")
		detail(c, 404, "静态文件不存在")
	})
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			detail(c, 404, "Not Found")
			return
		}
		p := filepath.Join(root, "index.html")
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		c.File(p)
	})
}

// serveEmbedded serves SPA assets from the go:embed FS baked into
// the binary at build time. This lets the Controller run without a
// static_dir on disk — the frontend ships inside the executable.
// If the embed FS only contains the placeholder .gitkeep (the
// frontend was never built before the Go binary was compiled), the
// method is a no-op and no static routes are registered.
func (a *API) serveEmbedded(r *gin.Engine) {
	sub, err := fs.Sub(webui.FS, "dist")
	if err != nil {
		return
	}
	// index.html is the canary: if it's missing the embed is empty
	// (only .gitkeep) and we skip static serving entirely.
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return
	}
	r.GET("/assets/*path", func(c *gin.Context) {
		rel := strings.TrimPrefix(c.Param("path"), "/")
		if rel != "" {
			if data, e := fs.ReadFile(sub, "assets/"+rel); e == nil {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
				c.Data(200, contentTypeFor(rel), data)
				return
			}
		}
		if strings.HasPrefix(rel, "index-") && strings.HasSuffix(rel, ".js") {
			c.Header("Cache-Control", "no-store")
			c.Data(200, "text/javascript", []byte("const u=new URL(location.href);u.searchParams.set('_frontend',Date.now().toString());location.replace(u);"))
			return
		}
		c.Header("Cache-Control", "no-store")
		detail(c, 404, "静态文件不存在")
	})
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			detail(c, 404, "Not Found")
			return
		}
		data, e := fs.ReadFile(sub, "index.html")
		if e != nil {
			detail(c, 404, "Not Found")
			return
		}
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		c.Data(200, "text/html; charset=utf-8", data)
	})
}

// contentTypeFor maps a filename extension to its MIME type. The
// result is used when serving embedded assets via c.Data, which
// does not infer the content type automatically.
func contentTypeFor(name string) string {
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
