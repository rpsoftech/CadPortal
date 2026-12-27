package handlers

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// The WhatsApp server's three webhooks (docs/whatsapp-webhook.md): messages to the stall number, messages
// the stall number sent by hand, and the status of messages the portal sent. No login: the
// X-Webhook-Secret header is the check. Wrong secrets are limited per client address so the secret
// cannot be guessed.

func (h *H) whatsappIncoming(c *gin.Context) { h.whatsappMessage(c, "in") }

func (h *H) whatsappOutgoing(c *gin.Context) { h.whatsappMessage(c, "out") }

func (h *H) whatsappMessage(c *gin.Context, direction string) {
	if !h.webhookSecret(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10) // a long message in any script
	var in service.InboundMessage
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	in.Direction = direction
	out, err := h.S.HandleInbound(c, in, time.Now())
	respond(c, http.StatusOK, out, err)
}

func (h *H) whatsappMessageStatus(c *gin.Context) {
	if !h.webhookSecret(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var in service.StatusUpdate
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.HandleStatus(c, in, time.Now())
	respond(c, http.StatusOK, out, err)
}

// webhookSecret answers the request itself and returns false unless its X-Webhook-Secret is right.
func (h *H) webhookSecret(c *gin.Context) bool {
	err := h.S.CheckInboundSecret(c, c.GetHeader("X-Webhook-Secret"))
	switch {
	case err == nil:
		return true
	case errors.Is(err, service.ErrInboundOff):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrInboundSecret):
		if !inboundFailLimiter().allow(c.ClientIP(), time.Now()) {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many wrong secrets; wait a minute"})
			return false
		}
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
	default:
		fail(c, err)
	}
	return false
}

var (
	inboundFailOnce sync.Once
	inboundFailInst *rateLimiter
)

// inboundFailLimiter allows a few wrong secrets per address, then one every 10 seconds.
func inboundFailLimiter() *rateLimiter {
	inboundFailOnce.Do(func() {
		inboundFailInst = &rateLimiter{burst: 10, every: 10 * time.Second, tokens: map[string]*bucket{}}
	})
	return inboundFailInst
}
