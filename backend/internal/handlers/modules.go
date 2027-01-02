package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/export"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// moduleRoutes says which module each API route belongs to, by the start of its path. Routes not
// listed belong to the base (designs, master data, users, settings) and are always on.
var moduleRoutes = []struct{ prefix, module string }{
	{"/api/v1/orders", service.ModuleOrders},
	{"/api/v1/exports/orders-csv", service.ModuleOrders},
	{"/api/v1/downloads/order-zip", service.ModuleOrders},
	{"/api/v1/costing-sheets", service.ModuleCosting},
	{"/api/v1/exhibitions", service.ModuleExhibitions},
	{"/api/v1/exhibition-orders", service.ModuleExhibitions},
	{"/api/v1/customers", service.ModuleExhibitions},
	{"/api/v1/design-links", service.ModuleExhibitions},
	{"/api/v1/stall-assets", service.ModuleExhibitions},
	{"/api/v1/stall/", service.ModuleExhibitions},
	{"/api/v1/whatsapp/", service.ModuleExhibitions},
	{"/api/v1/chatbot", service.ModuleChatbot},
	{"/api/v1/public/whatsapp", service.ModuleChatbot},
	{"/api/v1/public/visit", service.ModuleExhibitions},
	{"/api/v1/public/pick", service.ModuleExhibitions},
}

// routeModule is the module a route belongs to, or "" for the base.
func routeModule(path string) string {
	for _, r := range moduleRoutes {
		if path == r.prefix || strings.HasPrefix(path, r.prefix+"/") || (strings.HasSuffix(r.prefix, "/") && strings.HasPrefix(path, r.prefix)) {
			return r.module
		}
	}
	return ""
}

// moduleGate answers 404 for the routes of a module turned off on the Settings screen, so a hidden
// screen cannot be reached by its address either.
func (h *H) moduleGate() gin.HandlerFunc {
	return func(c *gin.Context) {
		if m := routeModule(c.FullPath()); m != "" && !h.S.ModuleOn(c, m) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "this part of the portal is turned off in Settings"})
			return
		}
		c.Next()
	}
}

// appInfo gives every signed-in screen the firm's name and which modules are on.
func (h *H) appInfo(c *gin.Context) {
	out, err := h.S.AppInfo(c)
	respond(c, http.StatusOK, out, err)
}

// paperBrand is the firm's name and logo for a PDF, from Settings.
func (h *H) paperBrand(ctx context.Context) export.Brand {
	name, logo := h.S.PaperBrand(ctx)
	return export.Brand{Name: name, Logo: logo}
}
