package api

import (
	"os"
	"path/filepath"
	"strings"

	"audiobook/backend/internal/security"

	"github.com/gin-gonic/gin"
)

// static wires the SPA assets and the catch-all NoRoute handler.
// Kept identical to the previous implementation; only the receiver
// type changed from *gin.Engine-wired standalone function to a
// method on API.
func (a *API) static(r *gin.Engine) {
	root := a.App.Config.StaticDir
	if st, e := os.Stat(root); e != nil || !st.IsDir() {
		return
	}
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
