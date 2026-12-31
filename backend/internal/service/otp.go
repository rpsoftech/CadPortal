package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// WhatsApp one-time codes. A visitor on the public form, or staff with the customer standing at
// the stall, asks for a code; it goes to the number on WhatsApp; the code typed back gives a proof
// that is used once to save the visitor or customer as WhatsApp-checked.
const (
	OTPPurposeVisitor = "visitor"
	OTPPurposeStaff   = "staff"

	otpTTL         = 10 * time.Minute
	otpMaxAttempts = 5
	// Each number gets 5 codes per 5 minutes (Keyur, Dec 25), on the form and from staff alike. Each
	// address on the public form gets 60 per quarter hour: enough that one phone cannot work through
	// many numbers, and loose because visitors on one venue Wi-Fi share an address.
	otpPhoneWindow   = 5 * time.Minute
	otpPerPhone      = 5
	otpIPWindow      = 15 * time.Minute
	otpPerIP         = 60
	otpProofTTL      = 30 * time.Minute
	otpCodeDigits    = 6
	otpSkippedNotice = "Number not checked with a WhatsApp code (skipped by staff)"
)

// OTPInput is the number a code is asked for, or checked against.
type OTPInput struct {
	CountryCode string `json:"country_code"`
	Mobile      string `json:"mobile"`
	Code        string `json:"code,omitempty"`
}

// OTPSent says where the code went. The answer is the same whether the number is known or not.
type OTPSent struct {
	CountryCode      string `json:"country_code"`
	Mobile           string `json:"mobile"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
}

// OTPChecked carries the proof to send with the form, and, once the number is proven, the details
// already saved for it so the visitor need not type them again.
type OTPChecked struct {
	Proof string         `json:"otp_proof"`
	Known *KnownCustomer `json:"known"`
}

// KnownCustomer is what a proven number may see of its own record.
type KnownCustomer struct {
	Name         string `json:"name"`
	City         string `json:"city"`
	ShopName     string `json:"shop_name"`
	CustomerType string `json:"customer_type"`
}

func otpHash(salt, code string) string {
	sum := sha256.Sum256([]byte("cadportal otp v1\x00" + salt + "\x00" + code))
	return salt + ":" + hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func randomCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%0*d", otpCodeDigits, n.Int64())
}

func proofHash(p string) string {
	sum := sha256.Sum256([]byte("cadportal otp proof v1\x00" + p))
	return hex.EncodeToString(sum[:])
}

// OTPMessage is the WhatsApp text that carries the code.
func OTPMessage(code, exhibitionName string) string {
	where := "R P Softech"
	if strings.TrimSpace(exhibitionName) != "" {
		where = strings.TrimSpace(exhibitionName)
	}
	return fmt.Sprintf("%s is your code for %s. It expires in %d minutes. Please do not share it.", code, where, int(otpTTL.Minutes()))
}

// SendOTP sends a new code to the number on WhatsApp. purpose is OTPPurposeVisitor (exhibitionID
// set, ip the visitor's address) or OTPPurposeStaff (uid set). Each number gets otpPerPhone codes
// per otpPhoneWindow, and each address on the public form otpPerIP per otpIPWindow.
func (s *Service) SendOTP(ctx context.Context, purpose string, exhibitionID int64, exhibitionName string, in OTPInput, ip string, uid int64) (OTPSent, error) {
	cc, mobile, err := NormalizePhone(in.CountryCode, in.Mobile)
	if err != nil {
		return OTPSent{}, err
	}
	sender := s.whatsApp(ctx)
	if sender == nil {
		// Logged, so the admin's WhatsApp log shows why visitors got no code.
		s.logOTP(ctx, cc, mobile, OTPMessage("••••••", exhibitionName), "failed", "WhatsApp sending is not set up on the Settings screen", "", uid)
		if purpose == OTPPurposeVisitor {
			return OTPSent{}, conflictf("we cannot send WhatsApp codes right now; please ask our staff to add you")
		}
		return OTPSent{}, ErrWhatsAppOff
	}
	var perPhone, perIP int
	secs := func(d time.Duration) string { return fmt.Sprintf("%d seconds", int(d.Seconds())) }
	if err := s.Pool.QueryRow(ctx, `SELECT
		  count(*) FILTER (WHERE country_code = $1 AND mobile = $2 AND created_at > now() - $4::interval),
		  count(*) FILTER (WHERE $3 <> '' AND client_ip = $3)
		FROM otp_challenges WHERE created_at > now() - greatest($4::interval, $5::interval)`,
		cc, mobile, ip, secs(otpPhoneWindow), secs(otpIPWindow)).Scan(&perPhone, &perIP); err != nil {
		return OTPSent{}, mapErr(err)
	}
	if perPhone >= otpPerPhone {
		return OTPSent{}, conflictf("too many codes were sent to this number; please wait %d minutes and try again", int(otpPhoneWindow.Minutes()))
	}
	if purpose == OTPPurposeVisitor && perIP >= otpPerIP {
		return OTPSent{}, conflictf("too many codes were asked for from this device; please wait %d minutes or ask our staff", int(otpIPWindow.Minutes()))
	}
	code := randomCode()
	var id int64
	if err := s.Pool.QueryRow(ctx, `INSERT INTO otp_challenges
		  (country_code, mobile, purpose, exhibition_id, code_hash, client_ip, created_by, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now() + $8::interval) RETURNING id`,
		cc, mobile, purpose, pgtype.Int8{Int64: exhibitionID, Valid: exhibitionID > 0}, otpHash(randomHex(8), code), ip,
		pgtype.Int8{Int64: uid, Valid: uid > 0}, fmt.Sprintf("%d seconds", int(otpTTL.Seconds()))).Scan(&id); err != nil {
		return OTPSent{}, mapErr(err)
	}
	to := WhatsAppNumber(cc, mobile)
	text, masked := OTPMessage(code, exhibitionName), OTPMessage("••••••", exhibitionName)
	if exhibitionID > 0 {
		if e, err := s.Q.GetExhibition(ctx, exhibitionID); err == nil {
			t, _, _ := s.effectiveTemplates(ctx, e)
			text = s.render(t.OTP, messageVars{OTP: code, Exhibition: e, VisitTime: time.Now()})
			masked = s.render(t.OTP, messageVars{OTP: "••••••", Exhibition: e, VisitTime: time.Now()})
		}
	}
	res, waID, sendErr := sendTextID(ctx, sender, to, text)
	sendErr = sentTo(to, res, sendErr)
	status, errText := "sent", ""
	if sendErr != nil {
		status, errText = "failed", sendErr.Error()
	} else if _, err := s.Pool.Exec(ctx, `UPDATE otp_challenges SET sent = true WHERE id = $1`, id); err != nil {
		return OTPSent{}, mapErr(err)
	}
	if err := s.logOTP(ctx, cc, mobile, masked, status, errText, waID, uid); err != nil {
		return OTPSent{}, err
	}
	if sendErr != nil {
		if purpose == OTPPurposeVisitor {
			// The reason stays in the admin's WhatsApp log; the visitor sees no server details.
			return OTPSent{}, conflictf("we could not send a code to this number on WhatsApp; please check the number, or ask our staff to add you")
		}
		return OTPSent{}, conflictf("the code was not sent: %v", sendErr)
	}
	return OTPSent{CountryCode: cc, Mobile: mobile, ExpiresInSeconds: int(otpTTL.Seconds())}, nil
}

// logOTP records a code's send in the WhatsApp log, with the code masked.
func (s *Service) logOTP(ctx context.Context, cc, mobile, masked, status, errText, waID string, uid int64) error {
	var customerID pgtype.Int8
	if c, err := s.Q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: cc, Mobile: mobile}); err == nil {
		customerID = pgtype.Int8{Int64: c.ID, Valid: true}
	}
	_, err := s.Q.LogWhatsappMessage(ctx, db.LogWhatsappMessageParams{
		CustomerID: customerID, Kind: "otp", ToNumber: WhatsAppNumber(cc, mobile), Body: masked,
		Status: status, Error: errText, SentBy: pgtype.Int8{Int64: uid, Valid: uid > 0}, WaMessageID: waID,
	})
	return mapErr(err)
}

// CheckOTP checks a typed code against the newest code sent to the number for this purpose (and
// exhibition). Each try is counted before the code is compared, so a code allows only a few
// guesses even when tried in parallel; once right it gives a proof for saving.
func (s *Service) CheckOTP(ctx context.Context, purpose string, exhibitionID int64, in OTPInput) (OTPChecked, error) {
	cc, mobile, err := NormalizePhone(in.CountryCode, in.Mobile)
	if err != nil {
		return OTPChecked{}, err
	}
	code := strings.TrimSpace(in.Code)
	if len(code) != otpCodeDigits || strings.Trim(code, "0123456789") != "" {
		return OTPChecked{}, invalid("type the %d-digit code from WhatsApp", otpCodeDigits)
	}
	var id int64
	var hash string
	var attempts int
	err = s.Pool.QueryRow(ctx, `UPDATE otp_challenges SET attempts = attempts + 1
		WHERE id = (SELECT id FROM otp_challenges
		             WHERE country_code = $1 AND mobile = $2 AND purpose = $3 AND ($4::bigint = 0 OR exhibition_id = $4)
		               AND sent AND verified_at IS NULL AND expires_at > now()
		             ORDER BY created_at DESC LIMIT 1)
		  AND attempts < $5
		RETURNING id, code_hash, attempts`, cc, mobile, purpose, exhibitionID, otpMaxAttempts).Scan(&id, &hash, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return OTPChecked{}, invalid("this code has expired, was tried too many times, or was not sent; ask for a new code")
	}
	if err != nil {
		return OTPChecked{}, mapErr(err)
	}
	salt, _, _ := strings.Cut(hash, ":")
	if subtle.ConstantTimeCompare([]byte(otpHash(salt, code)), []byte(hash)) != 1 {
		if left := otpMaxAttempts - attempts; left > 0 {
			return OTPChecked{}, invalid("that code is wrong; %d tries left", left)
		}
		return OTPChecked{}, invalid("that code is wrong; ask for a new code")
	}
	out := OTPChecked{Proof: randomHex(24)}
	tag, err := s.Pool.Exec(ctx, `UPDATE otp_challenges SET verified_at = now(), proof_hash = $2 WHERE id = $1 AND verified_at IS NULL`,
		id, proofHash(out.Proof))
	if err != nil {
		return OTPChecked{}, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return OTPChecked{}, invalid("this code was already used; ask for a new code")
	}
	if c, err := s.Q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: cc, Mobile: mobile}); err == nil {
		out.Known = &KnownCustomer{Name: c.Name, City: c.City, ShopName: c.ShopName, CustomerType: c.CustomerType}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return OTPChecked{}, mapErr(err)
	}
	return out, nil
}

// useOTPProof spends a proof for this number and purpose; it works once, within half an hour of
// the code being checked.
func useOTPProof(ctx context.Context, q *db.Queries, purpose, cc, mobile, proof string) error {
	proof = strings.TrimSpace(proof)
	if proof == "" {
		return invalid("check the mobile number with the WhatsApp code first")
	}
	n, err := q.UseOTPProof(ctx, db.UseOTPProofParams{
		ProofHash: pgtype.Text{String: proofHash(proof), Valid: true}, CountryCode: cc, Mobile: mobile, Purpose: purpose,
		MaxAge: pgtype.Interval{Microseconds: otpProofTTL.Microseconds(), Valid: true},
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return invalid("the WhatsApp check of this number has expired or was for another number; check it again")
	}
	return nil
}
