package handlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/auth"
	"github.com/rpsoftech/cad-portal/backend/internal/export"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Exhibitions, the customer list, exhibition orders and the public visitor form. Stall staff
// (reception), designers and admins use the staff routes; only admins create and change exhibitions.
func (h *H) registerExhibitions(v1 *gin.RouterGroup, stall, admin gin.HandlerFunc) {
	v1.GET("/settings", admin, h.getSettings)
	v1.PUT("/settings", admin, h.updateSettings)
	v1.POST("/settings/whatsapp-test", admin, h.whatsappTest)
	v1.POST("/customers/:id/welcome", stall, h.sendWelcome)
	v1.POST("/whatsapp/bulk", admin, h.sendBulk)
	v1.GET("/whatsapp/bulk", admin, h.listBulk)
	v1.POST("/whatsapp/bulk/:batch/cancel", admin, h.cancelBulk)
	v1.GET("/whatsapp/log", admin, h.whatsappLog)
	v1.GET("/exhibitions", stall, h.listExhibitions)
	v1.GET("/exhibitions/current", stall, h.currentExhibition)
	v1.POST("/exhibitions", admin, h.createExhibition)
	v1.GET("/exhibitions/:id", stall, h.getExhibition)
	v1.PUT("/exhibitions/:id", admin, h.updateExhibition)
	v1.POST("/exhibitions/:id/visitor-token", admin, h.newVisitorToken)
	v1.GET("/exhibitions/:id/messages", stall, h.getExhibitionMessages)
	v1.PUT("/exhibitions/:id/contact-card", admin, h.setExhibitionContactFile)
	v1.DELETE("/exhibitions/:id/contact-card", admin, h.clearExhibitionContactFile)
	v1.PUT("/exhibitions/:id/messages", admin, h.updateExhibitionMessages)
	v1.GET("/exhibitions/:id/visitor-poster.pdf", stall, h.visitorPoster)
	v1.GET("/exhibitions/:id/stall-assets", stall, h.exhibitionStallAssets)
	v1.POST("/exhibitions/:id/stall-assets", admin, h.addExhibitionStallAsset)
	v1.GET("/stall-assets", admin, h.defaultStallAssets)
	v1.POST("/stall-assets", admin, h.addDefaultStallAsset)
	v1.DELETE("/stall-assets/:id", admin, h.deleteStallAsset)
	v1.GET("/exhibitions/:id/top-designs", stall, h.topDesigns)
	v1.GET("/exhibitions/:id/day-stats", stall, h.dayStats)
	v1.POST("/exhibitions/:id/top-designs/send", admin, h.sendTopDesigns)
	v1.GET("/exhibitions/:id/backup-slips.pdf", stall, h.backupSlips)
	v1.GET("/exhibitions/:id/visitors", stall, h.listVisitors)
	v1.POST("/exhibitions/:id/visitors/:customer_id", stall, h.markVisit)
	v1.PUT("/exhibitions/:id/visitors/:customer_id/interest", stall, h.setVisitInterest)
	v1.GET("/exhibitions/:id/orders", stall, h.listExOrders)
	v1.POST("/exhibitions/:id/orders", stall, h.createExOrder)
	v1.GET("/exhibitions/:id/orders.pdf", stall, h.exOrdersDayPDF)
	v1.POST("/exhibitions/:id/order-photos", stall, h.addOrderPhoto)
	v1.GET("/exhibition-orders/:id", stall, h.getExOrder)
	v1.PUT("/exhibition-orders/:id", stall, h.updateExOrder)
	v1.GET("/exhibition-orders/:id/slip.pdf", stall, h.exOrderSlip)
	v1.POST("/exhibition-orders/:id/whatsapp", stall, h.sendExOrder)
	v1.GET("/whatsapp/status", stall, h.whatsappStatus)
	v1.POST("/exports/item-tags-pdf", stall, h.itemTagsPDF)
	// Stall staff look designs up here, never through /designs: code, name, size and gross weights only.
	v1.GET("/stall/designs", stall, h.stallDesigns)
	v1.GET("/stall/design-codes", stall, h.stallDesignCodes)
	v1.GET("/customers", stall, h.listCustomers)
	v1.GET("/customers/lookup", stall, h.lookupCustomer)
	v1.GET("/customers/cities", stall, h.customerCities)
	v1.POST("/customers/otp", stall, h.staffSendOTP)
	v1.POST("/customers/otp/check", stall, h.staffCheckOTP)
	v1.POST("/customers", stall, h.addCustomer)
	v1.POST("/customers/import", admin, h.importCustomers)
	v1.GET("/customers/:id", stall, h.getCustomer)
	v1.PUT("/customers/:id", stall, h.updateCustomer)
	v1.PUT("/customers/:id/mobile", admin, h.changeCustomerMobile) // Keyur, Dec 26: only his own login
	v1.POST("/customers/:id/remarks", stall, h.addRemark)
	v1.PUT("/customers/:id/opt-out", stall, h.setOptOut)
	v1.PUT("/customers/:id/staff-check", stall, h.setStaffCheck)
	v1.PUT("/customers/:id/card-photo", stall, h.setCardPhoto)
	v1.POST("/customers/:id/contacts", stall, h.addContacts)
	v1.GET("/customers/:id/liked", stall, h.likedDesigns)
	v1.POST("/customers/:id/liked", stall, h.likeDesign)
	v1.DELETE("/customers/:id/liked/:did", stall, h.unlikeDesign)
	v1.POST("/customers/:id/liked/send", stall, h.sendLikedDesigns)
	v1.PUT("/customers/:id/contacts/:cid", stall, h.updateContact)
	v1.DELETE("/customers/:id/contacts/:cid", stall, h.deleteContact)
	v1.GET("/customers/:id/design-links", stall, h.customerDesignLinks)
	v1.POST("/customers/:id/design-links", stall, h.createDesignLink)
	v1.POST("/design-links/:id/revoke", stall, h.revokeDesignLink)
	v1.GET("/customers/:id/queue/:qid", stall, h.customerQueuedMessage)
	v1.POST("/customers/:id/queue/:qid/retry", stall, h.retryQueuedMessage)

	// The visitor form: no login, only adds, never shows a customer. Limited per client address here
	// as well as in the web container.
	v1.GET("/public/visit/:token", h.publicVisit)
	v1.POST("/public/visit/:token", h.visitLimiter().middleware(), h.submitVisit)
	v1.POST("/public/visit/:token/otp", h.visitLimiter().middleware(), h.visitorSendOTP)
	v1.POST("/public/visit/:token/otp/check", h.visitLimiter().middleware(), h.visitorCheckOTP)

	// A visitor's own design link: no login; the token in the address is the key, and it expires.
	v1.GET("/public/pick/:token", h.visitLimiter().middleware(), h.openDesignLink)
	v1.POST("/public/pick/:token/order", h.visitLimiter().middleware(), h.sendLinkOrder)

	// The WhatsApp chat bot module: the WhatsApp server's webhooks (incoming, outgoing, status; the
	// secret header is the check) and, for admins, the screens that build flows.
	for _, p := range []string{"incoming", "outgoing", "status"} {
		v1.POST("/public/whatsapp/"+p, h.botWebhooks)
	}
	for _, r := range []struct{ method, path string }{
		{"GET", "/catalog"}, {"GET", "/settings"}, {"PUT", "/settings"}, {"PUT", "/secrets/:name"},
		{"GET", "/flows"}, {"POST", "/flows"}, {"GET", "/flows/:id"}, {"PUT", "/flows/:id"}, {"DELETE", "/flows/:id"},
		{"GET", "/flows/:id/conversations"}, {"GET", "/flows/:id/stats"}, {"GET", "/conversations"}, {"GET", "/conversations/:id"}, {"GET", "/hidden-senders"},
		{"POST", "/conversations/:id/hand-back"},
	} {
		v1.Handle(r.method, "/chatbot"+r.path, admin, h.botAdmin)
	}
	v1.GET("/exhibitions/:id/chat", stall, h.getExhibitionChat)
	v1.POST("/exhibitions/:id/chat", admin, h.makeExhibitionChat)
}

func (h *H) botWebhooks(c *gin.Context) {
	if h.S.Bot == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "the chat bot is not set up on this server"})
		return
	}
	http.StripPrefix("/api/v1/public/whatsapp", h.S.Bot.Webhooks()).ServeHTTP(c.Writer, c.Request)
}

func (h *H) botAdmin(c *gin.Context) {
	if h.S.Bot == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "the chat bot is not set up on this server"})
		return
	}
	if c.Request.Method != http.MethodGet {
		auditNote(c, "chatbot", "", c.Request.Method+" "+strings.TrimPrefix(c.Request.URL.Path, "/api/v1/chatbot"))
	}
	http.StripPrefix("/api/v1/chatbot", h.S.Bot.Admin()).ServeHTTP(c.Writer, c.Request)
}

func (h *H) getExhibitionChat(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.GetExhibitionChat(c, id)
	respond(c, http.StatusOK, out, err)
}

func (h *H) makeExhibitionChat(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.MakeExhibitionFlow(c, id)
	if err == nil {
		auditNote(c, "exhibition", idStr(id), "chat flow")
	}
	respond(c, http.StatusOK, out, err)
}

// ---------- Design links ----------

func (h *H) customerDesignLinks(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.CustomerDesignLinks(c, id, time.Now())
	respond(c, http.StatusOK, out, err)
}

func (h *H) createDesignLink(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBody)
	var in service.DesignLinkInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.CreateDesignLink(c, id, in, uid(c), time.Now())
	if err == nil {
		note := "design link " + idStr(out.ID)
		if out.QueueID > 0 {
			note += " queued on WhatsApp"
		}
		auditNote(c, "customer", idStr(id), note)
	}
	respond(c, http.StatusCreated, out, err)
}

func queueIDs(c *gin.Context) (int64, int64, bool) {
	id, ok := idParam(c)
	if !ok {
		return 0, 0, false
	}
	qid, err := strconv.ParseInt(c.Param("qid"), 10, 64)
	if err != nil || qid <= 0 {
		badRequest(c, "invalid message id")
		return 0, 0, false
	}
	return id, qid, true
}

// customerQueuedMessage says whether one queued WhatsApp message went, and why not when it failed.
func (h *H) customerQueuedMessage(c *gin.Context) {
	id, qid, ok := queueIDs(c)
	if !ok {
		return
	}
	out, err := h.S.CustomerQueuedMessage(c, id, qid)
	respond(c, http.StatusOK, out, err)
}

// retryQueuedMessage puts a failed message back in the send queue, on a staff member's press.
func (h *H) retryQueuedMessage(c *gin.Context) {
	id, qid, ok := queueIDs(c)
	if !ok {
		return
	}
	out, err := h.S.RetryQueuedMessage(c, id, qid)
	if err == nil {
		auditNote(c, "customer", idStr(id), "WhatsApp message "+idStr(qid)+" queued again")
	}
	respond(c, http.StatusAccepted, out, err)
}

func (h *H) revokeDesignLink(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.RevokeDesignLink(c, id, time.Now())
	if err == nil {
		auditNote(c, "design_link", idStr(id), "turned off")
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) openDesignLink(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	out, err := h.S.OpenDesignLink(c, c.Param("token"), time.Now())
	respond(c, http.StatusOK, out, err)
}

func (h *H) sendLinkOrder(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10) // a cart of a few hundred lines
	var in service.LinkOrderInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.SendLinkOrder(c, c.Param("token"), in, time.Now())
	respond(c, http.StatusCreated, out, err)
}

// ---------- WhatsApp codes ----------

func bindOTP(c *gin.Context) (service.OTPInput, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBody)
	var in service.OTPInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return in, false
	}
	return in, true
}

func (h *H) visitorSendOTP(c *gin.Context) {
	if in, ok := bindOTP(c); ok {
		out, err := h.S.SendVisitorOTP(c, c.Param("token"), in, c.ClientIP())
		respond(c, http.StatusOK, out, err)
	}
}

func (h *H) visitorCheckOTP(c *gin.Context) {
	if in, ok := bindOTP(c); ok {
		out, err := h.S.CheckVisitorOTP(c, c.Param("token"), in)
		respond(c, http.StatusOK, out, err)
	}
}

func (h *H) staffSendOTP(c *gin.Context) {
	if in, ok := bindOTP(c); ok {
		out, err := h.S.SendOTP(c, service.OTPPurposeStaff, 0, "", in, c.ClientIP(), uid(c))
		respond(c, http.StatusOK, out, err)
	}
}

func (h *H) staffCheckOTP(c *gin.Context) {
	if in, ok := bindOTP(c); ok {
		out, err := h.S.CheckOTP(c, service.OTPPurposeStaff, 0, in)
		out.Known = nil // staff look the customer up with /customers/lookup
		respond(c, http.StatusOK, out, err)
	}
}

func (h *H) lookupCustomer(c *gin.Context) {
	var eid int64
	if v := c.Query("exhibition_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			badRequest(c, "invalid exhibition_id")
			return
		}
		eid = n
	}
	out, err := h.S.LookupVisitor(c, c.Query("country_code"), c.Query("mobile"), eid)
	respond(c, http.StatusOK, out, err)
}

// customerCities lists the cities already saved on customers, for the city field's suggestions.
func (h *H) customerCities(c *gin.Context) {
	out, err := h.S.CustomerCities(c)
	respond(c, http.StatusOK, out, err)
}

func uid(c *gin.Context) int64 {
	id, _ := callerID(c)
	return id
}

func printedAt() string { return time.Now().UTC().Format("2006-01-02 15:04") + " UTC" }

// ---------- Exhibitions ----------

func (h *H) listExhibitions(c *gin.Context) {
	out, err := h.S.ListExhibitions(c)
	respond(c, http.StatusOK, out, err)
}

func (h *H) createExhibition(c *gin.Context) {
	var in service.ExhibitionInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.CreateExhibition(c, in, uid(c))
	if err == nil {
		auditNote(c, "exhibition", idStr(out.ID), out.Name)
	}
	respond(c, http.StatusCreated, out, err)
}

// currentExhibition is the exhibition on today (404 when none), which reception's add form offers to tick.
func (h *H) currentExhibition(c *gin.Context) {
	out, err := h.S.CurrentExhibition(c, time.Now())
	respond(c, http.StatusOK, out, err)
}

// dayStats is reception's "today" counter: day (2026-12-26) or every day when empty.
func (h *H) dayStats(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.ExhibitionDayStats(c, id, c.Query("day"))
	respond(c, http.StatusOK, out, err)
}

func (h *H) getExhibition(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.GetExhibition(c, id)
	respond(c, http.StatusOK, out, err)
}

func (h *H) updateExhibition(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in service.ExhibitionInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.UpdateExhibition(c, id, in)
	if err == nil {
		auditNote(c, "exhibition", idStr(id), out.Name)
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) newVisitorToken(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.NewVisitorToken(c, id)
	if err == nil {
		auditNote(c, "exhibition", idStr(id), "new visitor form address")
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) visitorPoster(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	e, err := h.S.GetExhibition(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	link := e.VisitorURL
	if link == "" { // no APP_BASE_URL: the address this request came to
		scheme := "https"
		if c.Request.TLS == nil && c.GetHeader("X-Forwarded-Proto") == "" {
			scheme = "http"
		} else if p := c.GetHeader("X-Forwarded-Proto"); p != "" {
			scheme = p
		}
		link = scheme + "://" + c.Request.Host + e.VisitorPath
	}
	dates := e.StartsOn
	if e.EndsOn != e.StartsOn {
		dates += " to " + e.EndsOn
	}
	pdf, err := export.RenderVisitorPoster(h.paperBrand(c), e.Name, e.Place, dates, link)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "visitor-form-qr.pdf"))
	c.Data(http.StatusOK, "application/pdf", pdf)
}

func (h *H) listVisitors(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.ListExhibitionVisitors(c, id)
	respond(c, http.StatusOK, out, err)
}

// markVisit records a saved customer as a visitor of this exhibition (reception's "Mark today's visit").
func (h *H) markVisit(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	cid, err := strconv.ParseInt(c.Param("customer_id"), 10, 64)
	if err != nil || cid <= 0 {
		badRequest(c, "invalid customer id")
		return
	}
	out, err := h.S.MarkVisit(c, id, cid, uid(c))
	respond(c, http.StatusOK, out, err)
}

func (h *H) setVisitInterest(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	cid, err := strconv.ParseInt(c.Param("customer_id"), 10, 64)
	if err != nil || cid <= 0 {
		badRequest(c, "invalid customer id")
		return
	}
	var in struct {
		Interest string `json:"interest"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.SetVisitInterest(c, id, cid, in.Interest)
	respond(c, http.StatusOK, out, err)
}

// ---------- Exhibition orders ----------

func (h *H) listExOrders(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	f := service.ExOrderFilter{Day: c.Query("day")}
	if v, err := optInt(c, "customer_id"); err != nil {
		badRequest(c, err.Error())
		return
	} else if v != nil {
		f.CustomerID = *v
	}
	out, err := h.S.ListExhibitionOrders(c, id, f)
	respond(c, http.StatusOK, out, err)
}

func (h *H) createExOrder(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in service.ExOrderInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.CreateExhibitionOrder(c, id, in, uid(c))
	if err == nil && out.Already {
		// The phone sent an order again that was made before: nothing new, nothing sent again.
		respond(c, http.StatusOK, out, nil)
		return
	}
	if err == nil {
		auditNote(c, "exhibition_order", idStr(out.ID), out.Number)
		// The slip goes to the customer right away, once per order; the order page's button resends it.
		if in.SendWhatsApp != nil && !*in.SendWhatsApp {
			out.AutoSend = "Send on WhatsApp was off, so the slip was not sent"
		} else if ok, why := h.S.OrderAutoSend(c, out); ok {
			out.AutoSend = "sending"
			go h.autoSendOrder(out.ID, uid(c))
		} else {
			out.AutoSend = why
		}
	}
	respond(c, http.StatusCreated, out, err)
}

// autoSendOrder sends a new order's slip on WhatsApp after the order is saved, so saving stays fast.
// The send claims the order first, so it goes once; a failure is in the WhatsApp log and on the
// order, and the order can then be sent from its page.
func (h *H) autoSendOrder(id, by int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d, err := h.S.GetExhibitionOrder(ctx, id)
	if err == nil {
		var pdf []byte
		if pdf, err = h.slipPDF(ctx, d); err == nil {
			_, err = h.S.SendExhibitionOrder(ctx, id, by, pdf, false)
		}
	}
	if err != nil {
		slog.Warn("order slip not sent on WhatsApp", "order", id, "error", err)
	}
}

// addOrderPhoto takes a photo of a piece for an order line as the raw body.
func (h *H) addOrderPhoto(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20+1))
	if err != nil {
		badRequest(c, "the photo must be at most 8 MB")
		return
	}
	out, err := h.S.AddOrderPhoto(c, id, data, uid(c))
	respond(c, http.StatusCreated, out, err)
}

func (h *H) getExOrder(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.GetExhibitionOrder(c, id)
	respond(c, http.StatusOK, out, err)
}

func (h *H) updateExOrder(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in service.ExOrderInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.UpdateExhibitionOrder(c, id, in)
	if err == nil {
		auditNote(c, "exhibition_order", idStr(id), out.Number+" "+out.Status)
	}
	respond(c, http.StatusOK, out, err)
}

// slipPDF draws an order's slip with a photo per line: the photo taken at the stall when the line has
// one, else the design's cover.
func (h *H) slipPDF(ctx context.Context, d service.ExOrderDetail) ([]byte, error) {
	photos := map[int32][]byte{}
	designs := map[int64][]byte{}
	for _, l := range d.Lines {
		if b := h.S.OrderLinePhoto(ctx, l.PhotoKey); b != nil {
			photos[l.Position] = b
			continue
		}
		if l.DesignID != nil {
			b, done := designs[*l.DesignID]
			if !done {
				b = h.S.DesignPhoto(ctx, *l.DesignID)
				designs[*l.DesignID] = b
			}
			photos[l.Position] = b
		}
	}
	return export.RenderExOrderSlip(h.paperBrand(ctx), d, photos, printedAt())
}

func (h *H) exOrderSlip(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	d, err := h.S.GetExhibitionOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	pdf, err := h.slipPDF(c, d)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", d.Number+".pdf"))
	c.Data(http.StatusOK, "application/pdf", pdf)
}

// exOrdersDayPDF prints one day's orders of an exhibition (today at the exhibition when day is left out).
func (h *H) exOrdersDayPDF(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	e, err := h.S.GetExhibition(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	day := c.Query("day")
	if day == "" {
		day = h.S.ExhibitionDay(time.Now())
	}
	rows, err := h.S.ListExhibitionOrders(c, id, service.ExOrderFilter{Day: day})
	if err != nil {
		fail(c, err)
		return
	}
	orders := make([]service.ExOrderDetail, 0, len(rows))
	for _, r := range rows {
		d, err := h.S.GetExhibitionOrder(c, r.ID)
		if err != nil {
			fail(c, err)
			return
		}
		orders = append(orders, d)
	}
	pdf, err := export.RenderExOrdersDay(h.paperBrand(c), e.Name, day, orders, printedAt())
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "orders-"+day+".pdf"))
	c.Data(http.StatusOK, "application/pdf", pdf)
}

// sendExOrder sends the order slip and text to the customer on WhatsApp. Body {"again": true} sends an
// order that was already sent.
func (h *H) sendExOrder(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Again bool `json:"again"`
	}
	_ = c.ShouldBindJSON(&in) // an empty body is a first send
	if !h.S.WhatsAppEnabled(c) {
		fail(c, service.ErrWhatsAppOff)
		return
	}
	d, err := h.S.GetExhibitionOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	pdf, err := h.slipPDF(c, d)
	if err != nil {
		fail(c, err)
		return
	}
	out, err := h.S.SendExhibitionOrder(c, id, uid(c), pdf, in.Again)
	auditNote(c, "exhibition_order", idStr(id), d.Number+" whatsapp")
	if err != nil && out.ID != 0 && errors.Is(err, service.ErrConflict) {
		// The attempt is logged on the order: answer with it, so the screen shows why.
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "order": out})
		return
	}
	respond(c, http.StatusOK, out, err)
}

// whatsappTest sends one test message with the saved WhatsApp settings and answers the result,
// including the WhatsApp server's own reason when it fails.
// With ?card=1 it sends the contact card (.vcf) instead of a text.
func (h *H) whatsappTest(c *gin.Context) {
	if in, ok := bindOTP(c); ok {
		send, what := h.S.SendWhatsAppTest, "test message"
		if c.Query("card") == "1" || c.Query("card") == "true" {
			send, what = h.S.SendWhatsAppTestCard, "test contact card"
		}
		out, err := send(c, in)
		if err == nil {
			auditNote(c, "settings", "whatsapp", what)
		}
		respond(c, http.StatusOK, out, err)
	}
}

// whatsappLog lists recent WhatsApp sends: ?failed=1 for failures only, ?kind=otp for one kind.
func (h *H) whatsappLog(c *gin.Context) {
	failed := c.Query("failed") == "1" || c.Query("failed") == "true"
	limit, _ := strconv.Atoi(c.Query("limit"))
	out, err := h.S.WhatsAppLog(c, failed, c.Query("kind"), limit)
	respond(c, http.StatusOK, out, err)
}

// setExhibitionContactFile takes an exhibition's own contact card: multipart with a "file" part (.vcf).
func (h *H) setExhibitionContactFile(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 200<<10)
	fh, err := c.FormFile("file")
	if err != nil {
		badRequest(c, "expected multipart/form-data with a \"file\" part (a .vcf contact card, at most 100 KB)")
		return
	}
	f, err := fh.Open()
	if err != nil {
		fail(c, err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 101<<10))
	if err != nil {
		fail(c, err)
		return
	}
	out, err := h.S.SetExhibitionContactFile(c, id, fh.Filename, data)
	if err == nil {
		auditNote(c, "exhibition", idStr(id), "contact card file")
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) clearExhibitionContactFile(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.SetExhibitionContactFile(c, id, "", nil)
	respond(c, http.StatusOK, out, err)
}

// sendWelcome queues an exhibition's welcome for a customer by hand: {"exhibition_id": 1, "again": false}.
// When one already went, it answers 409 with already_sent, and the screen asks before again=true.
func (h *H) sendWelcome(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		ExhibitionID int64 `json:"exhibition_id"`
		Again        bool  `json:"again"`
	}
	if !bindSmallJSON(c, &in) {
		return
	}
	if in.ExhibitionID <= 0 {
		badRequest(c, "exhibition_id is required")
		return
	}
	if err := h.S.SendWelcome(c, id, in.ExhibitionID, in.Again, uid(c)); err != nil {
		fail(c, err)
		return
	}
	auditNote(c, "customer", idStr(id), "welcome queued")
	c.JSON(http.StatusOK, gin.H{"queued": true})
}

// sendBulk writes one message to many visitors, through the queue. dry_run only counts and previews.
func (h *H) sendBulk(c *gin.Context) {
	var in service.BulkInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.SendBulk(c, in, uid(c))
	if err == nil && out.Queued {
		auditNote(c, "whatsapp", out.Batch, fmt.Sprintf("bulk message to %d", out.Recipients))
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) listBulk(c *gin.Context) {
	out, err := h.S.BulkBatches(c)
	respond(c, http.StatusOK, out, err)
}

func (h *H) cancelBulk(c *gin.Context) {
	n, err := h.S.CancelBulk(c, c.Param("batch"))
	if err == nil {
		auditNote(c, "whatsapp", c.Param("batch"), fmt.Sprintf("bulk message cancelled, %d not sent", n))
	}
	respond(c, http.StatusOK, gin.H{"cancelled": n}, err)
}

func (h *H) whatsappStatus(c *gin.Context) {
	on := h.S.WhatsAppEnabled(c)
	c.JSON(http.StatusOK, gin.H{"enabled": on, "staff_otp_required": on && h.S.StaffOTPRequired(c),
		"can_change_mobile": h.mayChangeMobile(c)})
}

// ---------- Customers ----------

func (h *H) listCustomers(c *gin.Context) {
	f := service.CustomerFilter{Query: c.Query("q"), Checked: c.Query("checked")}
	for name, dst := range map[string]*int32{"limit": &f.Limit, "offset": &f.Offset} {
		if s := c.Query(name); s != "" {
			v, err := strconv.ParseInt(s, 10, 32)
			if err != nil {
				badRequest(c, name+" must be an integer")
				return
			}
			*dst = int32(v)
		}
	}
	if v, err := optInt(c, "exhibition_id"); err != nil {
		badRequest(c, err.Error())
		return
	} else if v != nil {
		f.ExhibitionID = *v
	}
	out, total, err := h.S.ListCustomers(c, f)
	if err == nil {
		c.Header("X-Total-Count", strconv.Itoa(int(total)))
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) addCustomer(c *gin.Context) {
	var in struct {
		service.CustomerInput
		ExhibitionID int64 `json:"exhibition_id"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.AddCustomer(c, in.ExhibitionID, in.CustomerInput, uid(c))
	status := http.StatusCreated
	if err == nil {
		auditNote(c, "customer", idStr(out.ID), "")
		if out.Existing {
			status = http.StatusOK
		}
	}
	respond(c, status, out, err)
}

func (h *H) getCustomer(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.GetCustomer(c, id)
	respond(c, http.StatusOK, out, err)
}

func (h *H) updateCustomer(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in service.CustomerInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.UpdateCustomer(c, id, in)
	if err == nil {
		auditNote(c, "customer", idStr(id), "")
	}
	respond(c, http.StatusOK, out, err)
}

// mayChangeMobile: the caller is an admin whose sign-in email is named in CUSTOMER_MOBILE_EDITORS.
func (h *H) mayChangeMobile(c *gin.Context) bool {
	if auth.RoleFrom(c) != auth.Admin || len(h.MobileEditors) == 0 {
		return false
	}
	id, err := strconv.ParseInt(auth.UserIDFrom(c), 10, 64)
	if err != nil {
		return false
	}
	u, err := h.S.GetUser(c, id)
	return err == nil && slices.Contains(h.MobileEditors, strings.ToLower(u.Email))
}

// changeCustomerMobile corrects a customer's number: only the admin logins named in
// CUSTOMER_MOBILE_EDITORS (Keyur, Dec 26: "limit it to me").
func (h *H) changeCustomerMobile(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if !h.mayChangeMobile(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "only the login named on the server (CUSTOMER_MOBILE_EDITORS) can change a customer's mobile number"})
		return
	}
	var in struct {
		CountryCode string `json:"country_code"`
		Mobile      string `json:"mobile"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.ChangeCustomerPhone(c, id, in.CountryCode, in.Mobile, uid(c))
	if err == nil {
		auditNote(c, "customer", idStr(id), "mobile number changed")
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) addRemark(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Body         string `json:"body"`
		ExhibitionID int64  `json:"exhibition_id"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.AddCustomerRemark(c, id, in.ExhibitionID, in.Body, uid(c))
	respond(c, http.StatusCreated, out, err)
}

// ---------- The public visitor form ----------

func (h *H) publicVisit(c *gin.Context) {
	out, err := h.S.GetPublicExhibition(c, c.Param("token"))
	respond(c, http.StatusOK, out, err)
}

func (h *H) submitVisit(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBody)
	var in struct {
		Name        string `json:"name"`
		CountryCode string `json:"country_code"`
		Mobile      string `json:"mobile"`
		City        string `json:"city"`
		ShopName    string `json:"shop_name"`
		Type        string `json:"customer_type"`
		Consent     bool   `json:"whatsapp_consent"`
		OTPProof    string `json:"otp_proof"`
		Website     string `json:"website"` // a field people never see: only bots fill it
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if strings.TrimSpace(in.Website) != "" {
		c.JSON(http.StatusOK, service.VisitorFormResult{}) // look accepted, store nothing
		return
	}
	out, err := h.S.SubmitVisitorForm(c, c.Param("token"), service.CustomerInput{
		Name: in.Name, CountryCode: in.CountryCode, Mobile: in.Mobile, City: in.City, ShopName: in.ShopName, CustomerType: in.Type, WhatsappConsent: in.Consent, OTPProof: in.OTPProof,
	})
	respond(c, http.StatusOK, out, err)
}

// visitLimiter allows each client address a burst of visitor form submissions, then one every few
// seconds. Visitors at a stall may share one mobile network address, so it is generous; it is there
// to stop a script, not people.
type rateLimiter struct {
	mu     sync.Mutex
	burst  float64
	every  time.Duration
	tokens map[string]*bucket
	last   time.Time
}

type bucket struct {
	n    float64
	seen time.Time
}

var (
	visitLimiterOnce sync.Once
	visitLimiterInst *rateLimiter
)

func (h *H) visitLimiter() *rateLimiter {
	visitLimiterOnce.Do(func() {
		visitLimiterInst = &rateLimiter{burst: 30, every: 2 * time.Second, tokens: map[string]*bucket{}}
	})
	return visitLimiterInst
}

func (l *rateLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.last) > 10*time.Minute { // forget quiet addresses now and then
		for k, b := range l.tokens {
			if now.Sub(b.seen) > 10*time.Minute {
				delete(l.tokens, k)
			}
		}
		l.last = now
	}
	b := l.tokens[key]
	if b == nil {
		b = &bucket{n: l.burst, seen: now}
		l.tokens[key] = b
	}
	b.n += now.Sub(b.seen).Seconds() / l.every.Seconds()
	if b.n > l.burst {
		b.n = l.burst
	}
	b.seen = now
	if b.n < 1 {
		return false
	}
	b.n--
	return true
}

func (l *rateLimiter) middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		key := c.ClientIP()
		if ip := net.ParseIP(key); ip != nil && ip.To4() == nil {
			key = ip.Mask(net.CIDRMask(64, 128)).String() // an IPv6 client owns its whole /64
		}
		if !l.allow(key, time.Now()) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many forms from this address; please wait a minute"})
			return
		}
		c.Next()
	}
}

// itemTagsPDF prints item tags for a thermal label printer, one per page: QR code (the design code),
// the code in large type and the size. Default 81 x 12 mm.
func (h *H) itemTagsPDF(c *gin.Context) {
	var in struct {
		service.TagsRequest
		WidthMM  float64 `json:"width_mm"`
		HeightMM float64 `json:"height_mm"`
		// Layout is folded (the default: two halves, a QR code on each) or single (one strip).
		Layout string `json:"layout"`
		// FoldMM is where a folding tag folds (the first half's length) and Half2MM the second half's
		// printable length; 0 takes the defaults.
		FoldMM  float64 `json:"fold_mm"`
		Half2MM float64 `json:"half2_mm"`
		// ShiftMM moves the whole tag right (negative: left).
		ShiftMM float64 `json:"shift_mm"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if in.Layout != "" && in.Layout != "folded" && in.Layout != "single" {
		badRequest(c, "layout is folded or single")
		return
	}
	items, err := h.S.TagItems(c, in.TagsRequest)
	if err != nil {
		fail(c, err)
		return
	}
	pdf, err := export.RenderItemTags(items, export.TagSize{WidthMM: in.WidthMM, HeightMM: in.HeightMM, FoldMM: in.FoldMM, Half2MM: in.Half2MM, ShiftMM: in.ShiftMM}, in.Format == service.TagFormatWeights, in.Layout != "single")
	if err != nil {
		badRequest(c, err.Error())
		return
	}
	name := "item-tags.pdf"
	if in.Format == service.TagFormatWeights {
		name = "weight-tags.pdf"
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	c.Data(http.StatusOK, "application/pdf", pdf)
}

// stallDesignCodes gives a stall phone every design (code, name, size, alloy lock) to keep for orders
// made without internet.
func (h *H) stallDesignCodes(c *gin.Context) {
	out, err := h.S.StallDesignCodes(c)
	respond(c, http.StatusOK, out, err)
}

func (h *H) stallDesigns(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	out, err := h.S.StallDesigns(c, c.Query("q"), int32(limit))
	respond(c, http.StatusOK, out, err)
}

// ---------- Message wording ----------

func (h *H) getExhibitionMessages(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.GetExhibitionMessages(c, id)
	respond(c, http.StatusOK, out, err)
}

func (h *H) updateExhibitionMessages(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in service.ExhibitionMessagesInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.UpdateExhibitionMessages(c, id, in)
	if err == nil {
		auditNote(c, "exhibition", idStr(id), "messages")
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) setOptOut(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		OptOut bool `json:"opt_out"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.SetCustomerOptOut(c, id, in.OptOut)
	if err == nil {
		auditNote(c, "customer", idStr(id), map[bool]string{true: "opted out of WhatsApp", false: "opt-out removed"}[in.OptOut])
	}
	respond(c, http.StatusOK, out, err)
}

// importCustomers previews (commit false) or imports (commit true) a CSV of customers.
func (h *H) importCustomers(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 6<<20)
	var in service.CustomerImportInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body (the sheet may be over 5 MB)")
		return
	}
	out, err := h.S.ImportCustomers(c, in, uid(c))
	if err == nil && out.Committed {
		auditNote(c, "customer", "import", fmt.Sprintf("%d new, %d updated", out.New, out.Updated))
	}
	respond(c, http.StatusOK, out, err)
}

// ---------- Stall extras ----------

func (h *H) topDesigns(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.TopDesigns(c, id, c.Query("day"))
	respond(c, http.StatusOK, out, err)
}

// sendTopDesigns previews (preview true: who would get it and the text) or queues the top designs
// list for the exhibition's visitors who agreed to WhatsApp updates.
func (h *H) sendTopDesigns(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Day     string `json:"day"`
		Preview bool   `json:"preview"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.SendTopDesigns(c, id, in.Day, in.Preview, uid(c))
	if err == nil && out.Queued {
		auditNote(c, "exhibition", idStr(id), fmt.Sprintf("top designs queued on WhatsApp for %d visitors", out.Recipients))
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) backupSlips(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	e, err := h.S.GetExhibition(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	pages, _ := strconv.Atoi(c.DefaultQuery("pages", "5"))
	pages = max(1, min(pages, 50))
	pdf, err := export.RenderBackupSlips(e.Name, pages)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "backup-order-slips.pdf"))
	c.Data(http.StatusOK, "application/pdf", pdf)
}

func (h *H) likedDesigns(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.LikedDesigns(c, id)
	respond(c, http.StatusOK, out, err)
}

func (h *H) likeDesign(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		DesignCode   string `json:"design_code"`
		ExhibitionID int64  `json:"exhibition_id"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.LikeDesign(c, id, in.DesignCode, in.ExhibitionID, uid(c))
	respond(c, http.StatusOK, out, err)
}

func (h *H) unlikeDesign(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	did, err := strconv.ParseInt(c.Param("did"), 10, 64)
	if err != nil || did <= 0 {
		badRequest(c, "invalid design id")
		return
	}
	out, err := h.S.UnlikeDesign(c, id, did)
	respond(c, http.StatusOK, out, err)
}

func (h *H) sendLikedDesigns(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	err := h.S.SendLikedDesigns(c, id, uid(c))
	if err == nil {
		auditNote(c, "customer", idStr(id), "liked designs queued on WhatsApp")
	}
	respond(c, http.StatusAccepted, gin.H{"queued": err == nil}, err)
}

// ---------- Shop contacts ----------

func contactIDs(c *gin.Context) (int64, int64, bool) {
	id, ok := idParam(c)
	if !ok {
		return 0, 0, false
	}
	cid, err := strconv.ParseInt(c.Param("cid"), 10, 64)
	if err != nil || cid <= 0 {
		badRequest(c, "invalid contact id")
		return 0, 0, false
	}
	return id, cid, true
}

func (h *H) addContacts(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Contacts []service.ContactInput `json:"contacts"`
		Move     bool                   `json:"move"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.AddContacts(c, id, in.Contacts, in.Move, uid(c))
	if err == nil {
		auditNote(c, "customer", idStr(id), fmt.Sprintf("%d contact number(s) added", len(in.Contacts)))
	}
	respond(c, http.StatusOK, out, err)
}

func (h *H) updateContact(c *gin.Context) {
	id, cid, ok := contactIDs(c)
	if !ok {
		return
	}
	var in service.ContactUpdate
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.UpdateContact(c, id, cid, in, uid(c))
	respond(c, http.StatusOK, out, err)
}

func (h *H) deleteContact(c *gin.Context) {
	id, cid, ok := contactIDs(c)
	if !ok {
		return
	}
	err := h.S.DeleteContact(c, id, cid)
	if err == nil {
		auditNote(c, "customer", idStr(id), "contact number removed")
	}
	respond(c, http.StatusOK, gin.H{"deleted": err == nil}, err)
}

func (h *H) setStaffCheck(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Checked bool `json:"staff_checked"`
	}
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.SetStaffCheck(c, id, in.Checked, uid(c))
	respond(c, http.StatusOK, out, err)
}

// setCardPhoto takes the visiting card photo as the raw request body (image/jpeg, png or webp).
func (h *H) setCardPhoto(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20+1))
	if err != nil {
		badRequest(c, "the visiting card photo must be a picture of at most 8 MB")
		return
	}
	out, err := h.S.SetCardPhoto(c, id, data)
	if err == nil {
		auditNote(c, "customer", idStr(id), "visiting card photo")
	}
	respond(c, http.StatusOK, out, err)
}

// ---------- Settings (admin) ----------

func (h *H) getSettings(c *gin.Context) {
	out, err := h.S.GetSettings(c)
	respond(c, http.StatusOK, out, err)
}

// updateSettings changes the WhatsApp server, its token and the portal address. The token is stored
// encrypted and never sent back; the audit note never holds it.
func (h *H) updateSettings(c *gin.Context) {
	var in service.SettingsInput
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.UpdateSettings(c, in, uid(c))
	if err == nil {
		changed := []string{}
		if in.WhatsAppURL != nil {
			changed = append(changed, "whatsapp server")
		}
		if in.WhatsAppToken != nil {
			changed = append(changed, "whatsapp token")
		}
		if in.PublicBaseURL != nil {
			changed = append(changed, "portal address")
		}
		if in.OTPTemplate != nil || in.WelcomeTemplate != nil || in.ContactName != nil || in.ContactNumbers != nil || in.SendIntervalSeconds != nil {
			changed = append(changed, "message defaults")
		}
		if in.FirmName != nil || in.FirmShortName != nil || in.BrandColor != nil || in.BrandTextColor != nil {
			changed = append(changed, "firm name and colours")
		}
		if in.OrderPrefix != nil || in.ExhibitionOrderPrefix != nil {
			changed = append(changed, "order numbers")
		}
		auditNote(c, "settings", "exhibitions", strings.Join(changed, ", "))
	}
	respond(c, http.StatusOK, out, err)
}

// ---------- Stall pictures (labelled images reception shows visitors) ----------

func (h *H) exhibitionStallAssets(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.S.ExhibitionStallAssets(c, id)
	respond(c, http.StatusOK, out, err)
}

func (h *H) defaultStallAssets(c *gin.Context) {
	out, err := h.S.DefaultStallAssets(c)
	respond(c, http.StatusOK, out, err)
}

func (h *H) addExhibitionStallAsset(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	h.addStallAsset(c, id)
}

func (h *H) addDefaultStallAsset(c *gin.Context) { h.addStallAsset(c, 0) }

// addStallAsset takes the picture as the raw body and its label in ?title=.
func (h *H) addStallAsset(c *gin.Context, exhibitionID int64) {
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20+1))
	if err != nil {
		badRequest(c, "the picture must be at most 8 MB")
		return
	}
	out, err := h.S.AddStallAsset(c, service.StallAssetInput{ExhibitionID: exhibitionID, Title: c.Query("title"), Data: data}, uid(c))
	if err == nil {
		auditNote(c, "stall_asset", idStr(out.ID), "added "+out.Title)
	}
	respond(c, http.StatusCreated, out, err)
}

func (h *H) deleteStallAsset(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	err := h.S.DeleteStallAsset(c, id)
	if err == nil {
		auditNote(c, "stall_asset", idStr(id), "removed")
	}
	respond(c, http.StatusOK, gin.H{"deleted": true}, err)
}
