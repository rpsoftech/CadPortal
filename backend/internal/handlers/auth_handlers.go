package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/auth"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// bindSmallJSON reads a bounded JSON body; anything larger or malformed is a 400/413.
func bindSmallJSON(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBody)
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

func (h *H) ttl() time.Duration {
	if h.TokenTTL > 0 {
		return h.TokenTTL
	}
	return DefaultTokenTTL
}

type tokenResponse struct {
	Token     string           `json:"token"`
	ExpiresAt time.Time        `json:"expires_at"`
	User      service.UserView `json:"user"`
}

// issue opens a login (a row in the sessions table) and signs the token that belongs to it.
func (h *H) issue(ctx context.Context, u service.UserView) (tokenResponse, error) {
	now := time.Now()
	sid, err := h.S.CreateSession(ctx, u.ID, now.Add(h.ttl()))
	if err != nil {
		return tokenResponse{}, err
	}
	tok, exp, err := auth.IssueSession(h.JWTSecret, strconv.FormatInt(u.ID, 10), sid, auth.Role(u.Role), h.ttl(), now)
	return tokenResponse{Token: tok, ExpiresAt: exp, User: u}, err
}

// login is the only unauthenticated route. Every failure is the same 401.
func (h *H) login(c *gin.Context) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !bindSmallJSON(c, &in) {
		return
	}
	if in.Email == "" || in.Password == "" {
		badRequest(c, "email and password are required")
		return
	}
	u, err := h.S.Authenticate(c, in.Email, in.Password)
	if err != nil {
		if errors.Is(err, service.ErrInvalidCredentials) {
			h.recordLogin(c, false, in.Email, 0, http.StatusUnauthorized)
		}
		fail(c, err)
		return
	}
	resp, err := h.issue(c.Request.Context(), u)
	if err != nil {
		fail(c, err)
		return
	}
	h.recordLogin(c, true, "", u.ID, http.StatusOK)
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, resp)
}

func callerID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(auth.UserIDFrom(c), 10, 64)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return 0, false
	}
	return id, true
}

func (h *H) me(c *gin.Context) {
	id, ok := callerID(c)
	if !ok {
		return
	}
	u, err := h.S.GetUser(c, id)
	respond(c, http.StatusOK, u, err)
}

// changePassword also returns a fresh token, because the change invalidates every
// token issued before it, including the one used for this request.
func (h *H) changePassword(c *gin.Context) {
	id, ok := callerID(c)
	if !ok {
		return
	}
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !bindSmallJSON(c, &in) {
		return
	}
	if err := h.S.ChangePassword(c, id, in.CurrentPassword, in.NewPassword); err != nil {
		fail(c, err)
		return
	}
	auditNote(c, "user", idStr(id), "")
	u, err := h.S.GetUser(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	resp, err := h.issue(c.Request.Context(), u)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, resp)
}

// logout ends the caller's login at once, so a copy of the token stops working. The web app calls it when the
// user signs out; it is safe to call twice.
func (h *H) logout(c *gin.Context) {
	id, ok := callerID(c)
	if !ok {
		return
	}
	if err := h.S.EndSession(c.Request.Context(), id, auth.SessionIDFrom(c)); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *H) sessionMax() time.Duration {
	if h.SessionMax > 0 {
		return h.SessionMax
	}
	return DefaultSessionMax
}

// refresh keeps a login that is in use going: the web app calls it before its token runs out while the user
// is active, and gets a new token for the same login that ends SESSION_HOURS from now (at most
// SESSION_MAX_HOURS after sign-in). The login is the same row, so signing out still ends it at once, and the
// idle limit still ends it when nobody uses it. Past the maximum the expiry stops moving and the user signs in
// again. A signed-out, expired or idle login is refused by the middleware before it gets here.
func (h *H) refresh(c *gin.Context) {
	id, ok := callerID(c)
	if !ok {
		return
	}
	end, err := h.S.RenewSession(c.Request.Context(), id, auth.SessionIDFrom(c), h.ttl(), h.sessionMax())
	if errors.Is(err, service.ErrSessionOver) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	u, err := h.S.GetUser(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	now := time.Now()
	if !end.After(now) { // the login ran out between the check and the renewal
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return
	}
	tok, exp, err := auth.IssueSessionUntil(h.JWTSecret, strconv.FormatInt(u.ID, 10), auth.SessionIDFrom(c),
		auth.Role(u.Role), now, end)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, tokenResponse{Token: tok, ExpiresAt: exp, User: u})
}

func (h *H) listUsers(c *gin.Context) {
	out, err := h.S.ListUsers(c)
	respond(c, http.StatusOK, out, err)
}

func (h *H) createUser(c *gin.Context) {
	var in struct {
		Email    string `json:"email"`
		Name     string `json:"name"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if !bindSmallJSON(c, &in) {
		return
	}
	u, err := h.S.CreateUser(c, service.CreateUserInput(in))
	if err == nil {
		auditNote(c, "user", idStr(u.ID), u.Email+" ("+u.Role+")")
	}
	respond(c, http.StatusCreated, u, err)
}

func (h *H) updateUser(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	actor, ok := callerID(c)
	if !ok {
		return
	}
	var in struct {
		Name   string `json:"name"`
		Role   string `json:"role"`
		Active *bool  `json:"active"` // required: an omitted flag must not silently disable the user
	}
	if !bindSmallJSON(c, &in) {
		return
	}
	if in.Active == nil {
		badRequest(c, "active is required")
		return
	}
	u, err := h.S.UpdateUser(c, actor, id, in.Name, in.Role, *in.Active)
	if err == nil {
		auditNote(c, "", "", fmt.Sprintf("%s role=%s active=%t", u.Email, u.Role, *in.Active))
	}
	respond(c, http.StatusOK, u, err)
}

func (h *H) resetPassword(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in struct {
		NewPassword string `json:"new_password"`
	}
	if !bindSmallJSON(c, &in) {
		return
	}
	if err := h.S.SetPassword(c, id, in.NewPassword); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
