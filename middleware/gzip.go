package middleware

import (
	"compress/gzip"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"strings"
)

// 只压缩文本类资源；图片、音频、woff 本身已是压缩格式，再压一遍只费 CPU。
var compressibleExt = map[string]bool{
	".js": true, ".css": true, ".html": true, ".json": true,
	".svg": true, ".txt": true, ".xml": true, ".map": true,
}

// Each compressor retains a large dictionary. Keep a fixed budget even during bursts.
var gzipPool = func() chan *gzip.Writer {
	pool := make(chan *gzip.Writer, 8)
	for i := 0; i < cap(pool); i++ {
		pool <- gzip.NewWriter(io.Discard)
	}
	return pool
}()

type gzipWriter struct {
	gin.ResponseWriter
	writer *gzip.Writer
}

func (g *gzipWriter) Write(data []byte) (int, error) {
	if g.writer == nil {
		h := g.Header()
		// JSON is written in one chunk; templates can start with a tiny HTML fragment.
		if g.Written() || h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" ||
			(len(data) < 1024 && !strings.HasPrefix(h.Get("Content-Type"), "text/html")) {
			return g.ResponseWriter.Write(data)
		}
		select {
		case g.writer = <-gzipPool:
			g.writer.Reset(g.ResponseWriter)
			h.Del("Content-Length")
			h.Set("Content-Encoding", "gzip")
		default:
			return g.ResponseWriter.Write(data)
		}
	}
	return g.writer.Write(data)
}

func (g *gzipWriter) WriteString(s string) (int, error) {
	return g.Write([]byte(s))
}

func (g *gzipWriter) finish() {
	if g.writer != nil {
		_ = g.writer.Close()
		g.writer.Reset(io.Discard)
		gzipPool <- g.writer
		g.writer = nil
	}
}

func Gzip() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodHead || c.GetHeader("Upgrade") != "" || c.GetHeader("Sec-Websocket-Key") != "" ||
			strings.HasPrefix(c.Request.URL.Path, "/attachments/") || !shouldCompress(c.Request) {
			c.Next()
			return
		}
		c.Writer.Header().Add("Vary", "Accept-Encoding")
		if !strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
			c.Next()
			return
		}
		w := &gzipWriter{ResponseWriter: c.Writer}
		c.Writer = w
		defer w.finish()
		c.Next()
	}
}

func shouldCompress(r *http.Request) bool {
	path := r.URL.Path
	if idx := strings.LastIndex(path, "."); idx != -1 {
		return compressibleExt[strings.ToLower(path[idx:])]
	}
	return true
}
