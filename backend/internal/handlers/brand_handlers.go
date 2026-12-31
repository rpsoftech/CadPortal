package handlers

import (
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// brand gives the firm's names, colours and picture addresses to every page, before sign-in too.
func (h *H) brand(c *gin.Context) {
	out, err := h.S.Brand(c)
	c.Header("Cache-Control", "no-cache")
	respond(c, http.StatusOK, out, err)
}

// brandManifest describes the installed app in the firm's name, colours and icons.
func (h *H) brandManifest(c *gin.Context) {
	b, err := h.S.Brand(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Header("Content-Type", "application/manifest+json")
	c.JSON(http.StatusOK, b.Manifest())
}

// brandImage serves one picture as PNG. An address with the picture's version is kept by the browser for
// good; without one the browser asks each time and mostly hears "not changed".
func (h *H) brandImage(c *gin.Context) {
	name, isPNG := strings.CutSuffix(c.Param("name"), ".png")
	b, err := h.S.Brand(c)
	if err != nil {
		fail(c, err)
		return
	}
	version, ok := b.ImageVersion(name)
	if !ok || !isPNG {
		fail(c, service.ErrNotFound)
		return
	}
	head := func(version string) {
		cache := "no-cache"
		if c.Query("v") == version {
			cache = "public, max-age=31536000, immutable"
		}
		c.Header("Cache-Control", cache)
		c.Header("ETag", `"`+version+`"`)
	}
	if etagMatches(c.GetHeader("If-None-Match"), `"`+version+`"`) {
		head(version)
		c.Status(http.StatusNotModified)
		return
	}
	data, version, err := h.S.BrandImage(c, name)
	if err != nil {
		fail(c, err)
		return
	}
	head(version)
	c.Data(http.StatusOK, "image/png", data)
}

// etagMatches reads an If-None-Match header: "*", or a list of tags that may be marked weak (W/).
func etagMatches(header, etag string) bool {
	for tag := range strings.SplitSeq(header, ",") {
		if tag = strings.TrimSpace(tag); tag == "*" || strings.TrimPrefix(tag, "W/") == etag {
			return true
		}
	}
	return false
}

// setBrandImage stores a picture of the brand: multipart with a "file" part.
func (h *H) setBrandImage(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxBrandUpload+64<<10)
	fh, err := c.FormFile("file")
	if err != nil {
		badRequest(c, "expected multipart/form-data with a \"file\" part (a picture of at most 4 MB)")
		return
	}
	f, err := fh.Open()
	if err != nil {
		fail(c, err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		fail(c, err)
		return
	}
	out, err := h.S.SetBrandImage(c, c.Param("kind"), data, uid(c))
	respond(c, http.StatusOK, out, err)
}

func (h *H) clearBrandImage(c *gin.Context) {
	out, err := h.S.ClearBrandImage(c, c.Param("kind"))
	respond(c, http.StatusOK, out, err)
}
