package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/export"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Bare billing (estimate slips). Admin and designer only: wastage and labour are hidden from the
// other roles.

// maxBillingBody holds a document of the most lines with long names.
const maxBillingBody = 512 << 10

func (h *H) registerBilling(v1 *gin.RouterGroup, editor gin.HandlerFunc) {
	v1.POST("/billing/docs", editor, h.createBillingDoc)
	v1.GET("/billing/docs", editor, h.listBillingDocs)
	v1.GET("/billing/docs/:id", editor, h.getBillingDoc)
	v1.PUT("/billing/docs/:id", editor, h.updateBillingDoc)
	v1.POST("/billing/docs/:id/status", editor, h.setBillingStatus)
	v1.GET("/billing/docs/:id/slip.pdf", editor, h.billingSlip)
	v1.GET("/billing/items", editor, h.billingItems)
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
			*dst = int32(*v)
		}
	}
	rows, total, err := h.S.ListBillingDocs(c, c.Query("kind"), c.Query("status"), c.Query("q"), limit, offset)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("X-Total-Count", strconv.FormatInt(total, 10))
	c.JSON(http.StatusOK, rows)
}

func (h *H) getBillingDoc(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	d, err := h.S.GetBillingDoc(c, id)
	respond(c, http.StatusOK, d, err)
}

func (h *H) updateBillingDoc(c *gin.Context) {
	id, ok := idParam(c)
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
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !bindSmallJSON(c, &in) {
		return
	}
	d, err := h.S.SetBillingStatus(c, id, in.Status)
	if err == nil {
		auditNote(c, "billing_doc", "", d.Number+" "+d.Status)
	}
	respond(c, http.StatusOK, d, err)
}

func (h *H) billingSlip(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	d, err := h.S.GetBillingDoc(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	pdf, err := export.RenderEstimateSlip(slipDoc(d, h.S.BillingPrintedAt(time.Now())))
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
