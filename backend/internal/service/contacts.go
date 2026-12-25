package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

// A shop's other numbers: owners, partners, a manager. Staff add them (the public form takes only
// the visitor's own number), mark each as checked against the visiting card, and the WhatsApp
// server's answer to the first message says which ones are on WhatsApp.

type ContactInput struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	CountryCode string `json:"country_code"`
	Mobile      string `json:"mobile"`
}

// NumberTakenError says a number already belongs to another customer, as its own number or as a
// contact. A contact of another customer can be moved here; a customer's own number cannot.
type NumberTakenError struct {
	Number       string `json:"number"`
	CustomerID   int64  `json:"customer_id"`
	CustomerName string `json:"customer_name"`
	ShopName     string `json:"shop_name"`
	Movable      bool   `json:"movable"`
}

func (e *NumberTakenError) Error() string {
	who := e.CustomerName
	if e.ShopName != "" {
		who += " (" + e.ShopName + ")"
	}
	if e.Movable {
		return fmt.Sprintf("+%s is already a contact of %s; move it here instead?", e.Number, who)
	}
	return fmt.Sprintf("+%s is %s's own number; open that customer instead", e.Number, who)
}

var contactRoles = map[string]bool{"": true, "owner": true, "partner": true, "manager": true, "staff": true, "other": true}

// AddContacts adds several numbers to a customer at once and queues one welcome to all of them in
// a single WhatsApp call, whose answer marks each number as on WhatsApp or not. With move, a number
// that is another customer's contact is moved here.
func (s *Service) AddContacts(ctx context.Context, customerID int64, in []ContactInput, move bool, uid int64) ([]db.ListCustomerContactsRow, error) {
	if len(in) == 0 || len(in) > 10 {
		return nil, invalid("add 1 to 10 numbers at a time")
	}
	type clean struct{ name, role, cc, mobile string }
	var rows []clean
	seen := map[string]bool{}
	for i, c := range in {
		name, role := strings.TrimSpace(c.Name), strings.ToLower(strings.TrimSpace(c.Role))
		if utf8.RuneCountInString(name) > 120 {
			return nil, invalid("contact %d: the name is at most 120 characters", i+1)
		}
		if !contactRoles[role] {
			return nil, invalid("contact %d: role must be owner, partner, manager, staff or other", i+1)
		}
		cc, m, err := NormalizePhone(c.CountryCode, c.Mobile)
		if err != nil {
			return nil, invalid("contact %d: %v", i+1, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
		}
		if seen[cc+m] {
			return nil, invalid("+%s %s is in the list twice", cc, m)
		}
		seen[cc+m] = true
		rows = append(rows, clean{name, role, cc, m})
	}
	by := pgtype.Int8{Int64: uid, Valid: uid > 0}
	var to []string
	err := s.inTx(ctx, func(q *db.Queries) error {
		owner, err := q.GetCustomer(ctx, customerID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.cc == owner.CountryCode && r.mobile == owner.Mobile {
				return invalid("+%s %s is this customer's own number", r.cc, r.mobile)
			}
			if other, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: r.cc, Mobile: r.mobile}); err == nil {
				return &NumberTakenError{Number: r.cc + " " + r.mobile, CustomerID: other.ID, CustomerName: other.Name, ShopName: other.ShopName}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			k, err := q.GetContactByPhone(ctx, db.GetContactByPhoneParams{CountryCode: r.cc, Mobile: r.mobile})
			switch {
			case err == nil && k.CustomerID == customerID:
				return invalid("+%s %s is already a contact of this customer", r.cc, r.mobile)
			case err == nil && !move:
				return &NumberTakenError{Number: r.cc + " " + r.mobile, CustomerID: k.CustomerID, CustomerName: k.CustomerName, ShopName: k.CustomerShop, Movable: true}
			case err == nil:
				if _, err := q.MoveCustomerContact(ctx, db.MoveCustomerContactParams{ID: k.ID, CustomerID: customerID, Name: r.name, Role: r.role}); err != nil {
					return err
				}
			case errors.Is(err, pgx.ErrNoRows):
				if _, err := q.AddCustomerContact(ctx, db.AddCustomerContactParams{
					CustomerID: customerID, Name: r.name, Role: r.role, CountryCode: r.cc, Mobile: r.mobile, CreatedBy: by,
				}); err != nil {
					return err
				}
				to = append(to, WhatsAppNumber(r.cc, r.mobile))
			default:
				return err
			}
		}
		// One message to all the new numbers, in one call. It needs an exhibition for its wording.
		if len(to) == 0 || s.whatsApp(ctx) == nil {
			return nil
		}
		e, err := q.LatestCustomerExhibition(ctx, customerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		t, _, _ := s.effectiveTemplates(ctx, e)
		body := s.render(t.Welcome, messageVars{CustomerName: owner.ShopName, ShopName: owner.ShopName, Exhibition: e, VisitTime: time.Now()})
		if strings.TrimSpace(owner.ShopName) == "" {
			body = s.render(t.Welcome, messageVars{CustomerName: owner.Name, Exhibition: e, VisitTime: time.Now()})
		}
		_, err = q.QueueWhatsapp(ctx, db.QueueWhatsappParams{
			CustomerID: pgtype.Int8{Int64: customerID, Valid: true}, ExhibitionID: pgtype.Int8{Int64: e.ID, Valid: true},
			Kind: "greeting", ToNumbers: to, Body: body, CreatedBy: by,
		})
		return err
	})
	if err != nil {
		return nil, mapErr(err)
	}
	return nonNil(s.Q.ListCustomerContacts(ctx, customerID))
}

type ContactUpdate struct {
	Name         string `json:"name"`
	Role         string `json:"role"`
	StaffChecked bool   `json:"staff_checked"`
	OptedOut     bool   `json:"opted_out"`
}

// UpdateContact changes a contact's name or role, and the staff check and opt-out marks. The
// number itself cannot change: delete the contact and add the new number.
func (s *Service) UpdateContact(ctx context.Context, customerID, contactID int64, in ContactUpdate, uid int64) ([]db.ListCustomerContactsRow, error) {
	name, role := strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Role))
	if utf8.RuneCountInString(name) > 120 || !contactRoles[role] {
		return nil, invalid("the name is at most 120 characters; role must be owner, partner, manager, staff or other")
	}
	if _, err := s.Q.UpdateCustomerContact(ctx, db.UpdateCustomerContactParams{
		ID: contactID, CustomerID: customerID, Name: name, Role: role, OptedOut: in.OptedOut,
		StaffChecked: in.StaffChecked, CheckedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	}); err != nil {
		return nil, mapErr(err)
	}
	return nonNil(s.Q.ListCustomerContacts(ctx, customerID))
}

func (s *Service) DeleteContact(ctx context.Context, customerID, contactID int64) error {
	n, err := s.Q.DeleteCustomerContact(ctx, db.DeleteCustomerContactParams{ID: contactID, CustomerID: customerID})
	if err != nil {
		return mapErr(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetStaffCheck marks the customer's own number as matched with the visiting card, or not.
func (s *Service) SetStaffCheck(ctx context.Context, customerID int64, checked bool, uid int64) (db.Customer, error) {
	c, err := s.Q.SetCustomerStaffCheck(ctx, db.SetCustomerStaffCheckParams{
		ID: customerID, StaffChecked: checked, CheckedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	})
	return c, mapErr(err)
}

const maxCardPhoto = 8 << 20

// SetCardPhoto keeps a photo of the shop's visiting card on the customer, replacing an older one.
func (s *Service) SetCardPhoto(ctx context.Context, customerID int64, data []byte) (db.Customer, error) {
	if s.Store == nil {
		return db.Customer{}, conflictf("file storage is not set up on this server")
	}
	if len(data) == 0 || len(data) > maxCardPhoto {
		return db.Customer{}, invalid("the visiting card photo must be a picture of at most 8 MB")
	}
	ct := http.DetectContentType(data)
	if ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		return db.Customer{}, invalid("the visiting card photo must be a JPEG, PNG or WebP picture")
	}
	old, err := s.Q.GetCustomer(ctx, customerID)
	if err != nil {
		return db.Customer{}, mapErr(err)
	}
	key := fmt.Sprintf("customers/%d/card-%s", customerID, randomHex(8))
	if err := s.Store.PutMedia(ctx, key, ct, bytes.NewReader(data)); err != nil {
		return db.Customer{}, err
	}
	c, err := s.Q.SetCustomerCardPhoto(ctx, db.SetCustomerCardPhotoParams{ID: customerID, CardPhotoKey: key, CardPhotoType: ct})
	if err != nil {
		return db.Customer{}, mapErr(err)
	}
	if old.CardPhotoKey != "" {
		_ = s.Store.Delete(ctx, old.CardPhotoKey)
	}
	return c, nil
}

// CardPhotoURL is a short-lived link that shows the visiting card photo, or "" when there is none.
func (s *Service) CardPhotoURL(ctx context.Context, c db.Customer) string {
	if s.Store == nil || c.CardPhotoKey == "" {
		return ""
	}
	u, err := s.Store.PresignView(ctx, c.CardPhotoKey, c.CardPhotoType, MediaLinkTTL)
	if err != nil {
		return ""
	}
	return u
}

// recordResults writes the WhatsApp server's per-number answer on the customer or contact that holds
// each number, so later lists can go to WhatsApp numbers only.
func recordResults(ctx context.Context, q *db.Queries, res whatsapp.Results) error {
	for n, e := range res {
		status := "on_whatsapp"
		if errors.Is(e, whatsapp.ErrNotOnWhatsApp) {
			status = "not_on_whatsapp"
		} else if e != nil {
			continue // a failure that says nothing about the number
		}
		if err := q.RecordCustomerWhatsappResult(ctx, db.RecordCustomerWhatsappResultParams{Status: status, Number: n}); err != nil {
			return err
		}
		if err := q.RecordContactWhatsappResult(ctx, db.RecordContactWhatsappResultParams{Status: status, Number: n}); err != nil {
			return err
		}
	}
	return nil
}
