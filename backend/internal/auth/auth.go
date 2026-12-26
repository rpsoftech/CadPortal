// Package auth issues and verifies HS256 bearer tokens carrying a role claim and
// gates routes by role.
package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

type Role string

const (
	Admin      Role = "admin"
	Designer   Role = "designer"
	Production Role = "production"
	// Reception is stall staff at an exhibition: visitors, customers and exhibition orders, and a design
	// lookup with gross weights only. Never CAD files, costing, net weight, wastage, stone rates or master data.
	Reception Role = "reception"
)

// AllRoles is every role of the CAD portal proper, for routes any of them may call. Reception is left
// out on purpose: it gets only the routes that name it (see SignedIn and Stall).
var AllRoles = []Role{Admin, Designer, Production}

// SignedIn is every role there is, for the account routes and the master-data reads stall staff need
// (categories, tags, metals without wastage). Designs reach stall staff only through /stall/designs.
var SignedIn = []Role{Admin, Designer, Production, Reception}

// Stall is who works with exhibitions, customers and exhibition orders.
var Stall = []Role{Admin, Designer, Reception}

// Editors may change designs, variations and seats.
var Editors = []Role{Admin, Designer}

func (r Role) Valid() bool { return r == Admin || r == Designer || r == Production || r == Reception }

type Claims struct {
	Role Role `json:"role"`
	// SessionID names the login this token belongs to (the sessions table). Tokens without one come from
	// before sessions existed, or from a signed download link, which is checked another way.
	SessionID string `json:"sid,omitempty"`
	jwt.RegisteredClaims
}

// Validator is an optional per-request check on a token that already passed
// signature and expiry (for example: the user still exists, is active, still has
// this role, and has not changed their password since the token was issued).
//
// It returns ok=false for a token that is genuinely no longer valid (401). It returns
// an error only when it could not decide, such as a database outage; that is a 503, so a
// brief outage does not sign every user out.
type Validator func(ctx context.Context, c Claims) (ok bool, err error)

// SessionState is what the session check found out about a token's login.
type SessionState int

const (
	// SessionActive: the login is open and has been used recently enough.
	SessionActive SessionState = iota
	// SessionIdle: the login went too long without a request. The user simply signs in again.
	SessionIdle
	// SessionEnded: the login was signed out, has expired, never existed, or the token carries no session.
	SessionEnded
)

// SessionChecker decides whether a token's login is still open, and counts the request as activity. Like
// Validator it returns an error only when it could not decide (a database outage), which is a 503.
type SessionChecker func(ctx context.Context, c Claims) (SessionState, error)

// CodeIdleTimeout is the "code" of the 401 answer for a login that went idle, so the web app can say why.
const CodeIdleTimeout = "idle_timeout"

// Authenticator verifies tokens. A nil Validate means signature and expiry only, and a nil Session means the
// token's login is not looked up (only tests leave it out).
type Authenticator struct {
	Secret   []byte
	Validate Validator
	Session  SessionChecker
}

const (
	roleKey    = "auth.role"
	userKey    = "auth.user"
	sessionKey = "auth.session"
)

// Issue signs a token for subject with the given role.
func Issue(secret []byte, subject string, role Role, ttl time.Duration) (string, error) {
	tok, _, err := IssueAt(secret, subject, role, ttl, time.Now())
	return tok, err
}

// IssueAt is Issue with an explicit issue time; it also returns the expiry.
func IssueAt(secret []byte, subject string, role Role, ttl time.Duration, now time.Time) (string, time.Time, error) {
	return IssueSession(secret, subject, "", role, ttl, now)
}

// IssueSession is IssueAt for a token that belongs to the login sessionID.
func IssueSession(secret []byte, subject, sessionID string, role Role, ttl time.Duration, now time.Time) (string, time.Time, error) {
	return IssueSessionUntil(secret, subject, sessionID, role, now, now.Add(ttl))
}

// IssueSessionUntil is IssueSession with an explicit expiry: a renewed login's token ends when its row does.
func IssueSessionUntil(secret []byte, subject, sessionID string, role Role, now, exp time.Time) (string, time.Time, error) {
	if !role.Valid() {
		return "", time.Time{}, errors.New("auth: unknown role")
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		Role: role, SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: subject, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(exp),
		},
	}).SignedString(secret)
	return tok, exp, err
}

// Require returns middleware that accepts only the listed roles. A missing or
// invalid token is 401; a valid token with the wrong role is 403.
func (a *Authenticator) Require(roles ...Role) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || raw == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
			return
		}
		var cl Claims
		tok, err := jwt.ParseWithClaims(raw, &cl, func(*jwt.Token) (any, error) { return a.Secret, nil },
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
		if err != nil || !tok.Valid || !cl.Role.Valid() || cl.Subject == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}
		if a.Validate != nil {
			ok, err := a.Validate(c.Request.Context(), cl)
			if err != nil {
				_ = c.Error(err) // detail stays in server logs
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "service temporarily unavailable"})
				return
			}
			if !ok {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
				return
			}
		}
		if a.Session != nil {
			state, err := a.Session(c.Request.Context(), cl)
			if err != nil {
				_ = c.Error(err)
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "service temporarily unavailable"})
				return
			}
			switch state {
			case SessionActive:
			case SessionIdle:
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
					"error": "you were signed out after a period without activity", "code": CodeIdleTimeout})
				return
			default:
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
				return
			}
		}
		// Identify the caller before the role check, so a refused request can still be
		// attributed to them (the audit log records who tried).
		c.Set(roleKey, cl.Role)
		c.Set(userKey, cl.Subject)
		c.Set(sessionKey, cl.SessionID)
		if !slices.Contains(roles, cl.Role) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "role not permitted"})
			return
		}
		c.Next()
	}
}

// SetCaller marks the request as made by subject with role, for a route that is authorised by something
// other than a bearer token (a signed download link), so the audit log still names who acted.
func SetCaller(c *gin.Context, subject string, role Role) {
	c.Set(roleKey, role)
	c.Set(userKey, subject)
}

// Require is shorthand for a stateless Authenticator (signature and expiry only).
func Require(secret []byte, roles ...Role) gin.HandlerFunc {
	return (&Authenticator{Secret: secret}).Require(roles...)
}

// RoleFrom returns the authenticated caller's role ("" outside Require).
func RoleFrom(c *gin.Context) Role {
	r, _ := c.Get(roleKey)
	role, _ := r.(Role)
	return role
}

// SessionIDFrom returns the login the authenticated request belongs to ("" outside Require, or for a token
// without a session).
func SessionIDFrom(c *gin.Context) string {
	u, _ := c.Get(sessionKey)
	id, _ := u.(string)
	return id
}

// UserIDFrom returns the authenticated caller's user id ("" outside Require).
func UserIDFrom(c *gin.Context) string {
	u, _ := c.Get(userKey)
	id, _ := u.(string)
	return id
}
