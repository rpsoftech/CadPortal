package handlers

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/auth"
	"github.com/rpsoftech/cad-portal/backend/internal/export"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Bare billing (estimate slips). Reception makes bills at the stall; purchases and opening stock are for
// admin and designer only.

// maxBillingBody holds a document of the most lines with long names.
const maxBillingBody = 512 << 10

func (h *H) registerBilling(v1 *gin.RouterGroup, stall, editor gin.HandlerFunc) {
	v1.POST("/billing/docs", stall, h.createBillingDoc)
	v1.GET("/billing/docs", stall, h.listBillingDocs)
	v1.GET("/billing/docs/:id", stall, h.getBillingDoc)
	v1.PUT("/billing/docs/:id", stall, h.updateBillingDoc)
	v1.POST("/billing/docs/:id/status", stall, h.setBillingStatus)
	v1.GET("/billing/docs/:id/slip.pdf", stall, h.billingSlip)
	v1.GET("/billing/items", stall, h.billingItems)
	v1.GET("/billing/stock", editor, h.billingStock)
}

// billingKindOK refuses reception anything but bills.
func billingKindOK(c *gin.Context, kind string) bool {
	if auth.RoleFrom(c) != auth.Reception || kind == service.BillSale {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "reception works with bills only"})
	return false
}

// billingDocID reads the id in the path and checks that the role may use that document. A document never
// changes its kind, so the check holds for the call that follows.
func (h *H) billingDocID(c *gin.Context) (int64, bool) {
	if auth.RoleFrom(c) != auth.Reception {
		return idParam(c)
	}
	d, ok := h.readBillingDoc(c)
	return d.ID, ok
}

// readBillingDoc loads the document in the path, if the role may use it.
func (h *H) readBillingDoc(c *gin.Context) (service.BillingDoc, bool) {
	id, ok := idParam(c)
	if !ok {
		return service.BillingDoc{}, false
	}
	d, err := h.S.GetBillingDoc(c, id)
	if err != nil {
		fail(c, err)
		return service.BillingDoc{}, false
	}
	return d, billingKindOK(c, d.Kind)
}

func bindBilling(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBillingBody)
	if err := c.ShouldBindJSON(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request too large"})
		} else {
			badRequest(c, "invalid JSON body")
		}
		return false
	}
	return true
}

func (h *H) createBillingDoc(c *gin.Context) {
	var in service.BillingInput
	if !bindBilling(c, &in) {
		return
	}
	// An unknown kind is a 400 from the service, for every role.
	if service.KnownBillingKind(in.Kind) && !billingKindOK(c, in.Kind) {
		return
	}
	d, created, err := h.S.CreateBillingDoc(c, in, currentUserID(c))
	status := http.StatusOK // the same client_ref again
	if created {
		status = http.StatusCreated
	}
	if err == nil {
		auditNote(c, "billing_doc", idStr(d.ID), d.Number)
	}
	respond(c, status, d, err)
}

func (h *H) listBillingDocs(c *gin.Context) {
	var limit, offset int32
	for name, dst := range map[string]*int32{"limit": &limit, "offset": &offset} {
		v, err := optInt(c, name)
		if err != nil {
			badRequest(c, err.Error())
			return
		}
		if v != nil {
			if *v < 0 || *v > math.MaxInt32 {
				badRequest(c, fmt.Sprintf("%s must be 0 to %d", name, math.MaxInt32))
				return
			}
			*dst = int32(*v)
		}
	}
	kind := c.Query("kind")
	if kind == "" && auth.RoleFrom(c) == auth.Reception {
		kind = service.BillSale
	}
	if !billingKindOK(c, kind) {
		return
	}
	rows, total, err := h.S.ListBillingDocs(c, kind, c.Query("status"), c.Query("q"), limit, offset)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("X-Total-Count", strconv.FormatInt(total, 10))
	c.JSON(http.StatusOK, rows)
}

func (h *H) getBillingDoc(c *gin.Context) {
	if d, ok := h.readBillingDoc(c); ok {
		c.JSON(http.StatusOK, d)
	}
}

func (h *H) updateBillingDoc(c *gin.Context) {
	id, ok := h.billingDocID(c)
	if !ok {
		return
	}
	var in service.BillingInput
	if !bindBilling(c, &in) {
		return
	}
	d, err := h.S.UpdateBillingDoc(c, id, in)
	if err == nil {
		auditNote(c, "billing_doc", "", d.Number)
	}
	respond(c, http.StatusOK, d, err)
}

func (h *H) setBillingStatus(c *gin.Context) {
	id, ok := h.billingDocID(c)
	if !ok {
		return
	}
	var in struct {
		Status    string     `json:"status"`
		UpdatedAt *time.Time `json:"updated_at"`
	}
	if !bindSmallJSON(c, &in) {
		return
	}
	d, err := h.S.SetBillingStatus(c, id, in.Status, in.UpdatedAt)
	if err == nil {
		auditNote(c, "billing_doc", "", d.Number+" "+d.Status)
	}
	respond(c, http.StatusOK, d, err)
}

func (h *H) billingSlip(c *gin.Context) {
	d, ok := h.readBillingDoc(c)
	if !ok {
		return
	}
	auditNote(c, "billing_doc", "", d.Number)
	pdf, err := export.RenderEstimateSlip(h.paperBrand(c), slipDoc(d, h.S.BillingPrintedAt(time.Now())))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("inline; filename=%q", d.Number+".pdf"))
	c.Data(http.StatusOK, "application/pdf", pdf)
}

func slipDoc(d service.BillingDoc, printed string) export.SlipDoc {
	date := d.DocDate
	if t, err := time.Parse(time.DateOnly, d.DocDate); err == nil {
		date = t.Format("02 Jan 2006")
	}
	out := export.SlipDoc{
		Kind: d.Kind, Number: d.Number, Date: date, Generated: printed, PartyName: d.PartyName, PartyMobile: d.PartyMobile,
		Notes: d.Notes, Cancelled: d.Status == service.BillCancelled, Lines: make([]export.SlipLine, len(d.Lines)),
		Gross: d.Totals.Gross, Net: d.Totals.Net, FineGold: d.Totals.FineGold, FineSilver: d.Totals.FineSilver,
		LabourRs: d.Totals.LabourRs, Pieces: int(d.Totals.Pieces),
	}
	for i, l := range d.Lines {
		pieces := 0
		if l.Pieces != nil {
			pieces = int(*l.Pieces)
		}
		out.Lines[i] = export.SlipLine{
			No: int(l.Position), Item: l.ItemName, Category: l.CategoryName, Purity: l.Purity, Metal: l.Metal, Pieces: pieces,
			Gross: l.GrossWeightG, Net: l.NetWeightG, Touch: l.Touch, Wastage: l.WastagePct, LabourType: l.LabourType,
			LabourValue: l.LabourValue, Fine: l.FineG, LabourRs: l.LabourRs,
		}
	}
	return out
}

func (h *H) billingItems(c *gin.Context) {
	out, err := h.S.SearchBillingItems(c, c.Query("q"))
	respond(c, http.StatusOK, out, err)
}

func (h *H) billingStock(c *gin.Context) {
	out, err := h.S.BillingStock(c)
	respond(c, http.StatusOK, out, err)
}
