package handlers

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// whatsappInbound takes a message to or from the stall's WhatsApp number from Keyur's WhatsApp server
// (docs/ggjs-exhibition.md, "Incoming WhatsApp messages"). No login: the X-Webhook-Secret header is
// the check. Wrong secrets are limited per client address so the secret cannot be guessed.
func (h *H) whatsappInbound(c *gin.Context) {
	ip := c.ClientIP()
	if err := h.S.CheckInboundSecret(c, c.GetHeader("X-Webhook-Secret")); err != nil {
		switch {
		case errors.Is(err, service.ErrInboundOff):
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		case errors.Is(err, service.ErrInboundSecret):
			if !inboundFailLimiter().allow(ip, time.Now()) {
				c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many wrong secrets; wait a minute"})
				return
			}
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		default:
			fail(c, err)
		}
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10) // a long message in any script
	var in service.InboundMessage
	if c.ShouldBindJSON(&in) != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	out, err := h.S.HandleInbound(c, in, time.Now())
	respond(c, http.StatusOK, out, err)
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
