package handler_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/auth"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/grpcclient"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/handler"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/metrics"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/pb/paymentv1"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/repository"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/service"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/webhook"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type okPinger struct{ err error }

func (p okPinger) Ping(_ context.Context) error { return p.err }

type noopPublisher struct{}

func (noopPublisher) Publish(_ context.Context, _ string, _ any) error { return nil }

type mockPayments struct{}

func (mockPayments) CreatePaymentIntent(_ context.Context, _ grpcclient.PaymentIntentInput) (grpcclient.PaymentResult, error) {
	return grpcclient.PaymentResult{PaymentID: uuid.New(), Status: paymentv1.PaymentStatus_PENDING}, nil
}
func (mockPayments) GetPaymentStatus(_ context.Context, paymentID uuid.UUID) (grpcclient.PaymentResult, error) {
	return grpcclient.PaymentResult{PaymentID: paymentID, Status: paymentv1.PaymentStatus_PAID}, nil
}
func (mockPayments) RefundPayment(_ context.Context, input grpcclient.RefundPaymentInput) (grpcclient.RefundPaymentResult, error) {
	return grpcclient.RefundPaymentResult{
		RefundID:            "re_http_" + input.TransactionID.String()[:8],
		Status:              "refunded",
		RefundedAmountMinor: 10000,
		Currency:            "TRY",
	}, nil
}

type simpleCheckin struct {
	mu    sync.Mutex
	locks map[string]bool
	done  map[string]bool
}

func (c *simpleCheckin) IsCheckedIn(_ context.Context, qr string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.done[qr], nil
}
func (c *simpleCheckin) AcquireScanLock(_ context.Context, qr string, _ time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.locks[qr] {
		return false, nil
	}
	c.locks[qr] = true
	return true, nil
}
func (c *simpleCheckin) ReleaseScanLock(_ context.Context, qr string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.locks, qr)
	return nil
}
func (c *simpleCheckin) MarkCheckedIn(_ context.Context, qr string, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.done[qr] = true
	return nil
}
func (c *simpleCheckin) ClearCheckIn(_ context.Context, qr string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.done, qr)
	delete(c.locks, qr)
	return nil
}

type simpleRepo struct {
	mu              sync.Mutex
	ticketTypes     map[uuid.UUID]domain.TicketType
	eventCapacities map[uuid.UUID]int
	promoCodes      map[uuid.UUID]domain.PromoCode
	tickets           map[uuid.UUID]domain.Ticket
	waitlist          []domain.WaitlistEntry
	webhooks          map[uuid.UUID]domain.WebhookEndpoint
	webhookDeliveries []domain.WebhookDelivery
	byQR              map[string]uuid.UUID
}

func (r *simpleRepo) CreateTicketType(_ context.Context, tt domain.TicketType) (domain.TicketType, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tt.Remaining = tt.Quota
	r.ticketTypes[tt.ID] = tt
	return tt, nil
}
func (r *simpleRepo) ListActiveTicketTypes(_ context.Context, eventID uuid.UUID) ([]domain.TicketType, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.TicketType, 0)
	for _, tt := range r.ticketTypes {
		if tt.EventID == eventID && tt.IsActive {
			out = append(out, tt)
		}
	}
	return out, nil
}
func (r *simpleRepo) GetTicketTypeByID(_ context.Context, eventID, ticketTypeID uuid.UUID) (domain.TicketType, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tt, ok := r.ticketTypes[ticketTypeID]
	if !ok || tt.EventID != eventID {
		return domain.TicketType{}, domain.ErrNotFound
	}
	return tt, nil
}
func (r *simpleRepo) CreatePromoCode(_ context.Context, promo domain.PromoCode) (domain.PromoCode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.promoCodes == nil {
		r.promoCodes = make(map[uuid.UUID]domain.PromoCode)
	}
	for _, existing := range r.promoCodes {
		if existing.EventID == promo.EventID && existing.Code == promo.Code {
			return domain.PromoCode{}, domain.ErrDuplicatePromoCode
		}
	}
	if promo.ID == uuid.Nil {
		promo.ID = uuid.New()
	}
	promo.CreatedAt = time.Now().UTC()
	r.promoCodes[promo.ID] = promo
	return promo, nil
}
func (r *simpleRepo) ListPromoCodes(_ context.Context, eventID uuid.UUID) ([]domain.PromoCode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.PromoCode, 0)
	for _, p := range r.promoCodes {
		if p.EventID == eventID {
			out = append(out, p)
		}
	}
	return out, nil
}
func (r *simpleRepo) GetPromoCodeByID(_ context.Context, promoCodeID uuid.UUID) (domain.PromoCode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.promoCodes[promoCodeID]
	if !ok {
		return domain.PromoCode{}, domain.ErrPromoNotFound
	}
	return p, nil
}
func (r *simpleRepo) GetPromoCodeByEventAndCode(_ context.Context, eventID uuid.UUID, code string) (domain.PromoCode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.promoCodes {
		if p.EventID == eventID && p.Code == code {
			return p, nil
		}
	}
	return domain.PromoCode{}, domain.ErrPromoNotFound
}
func (r *simpleRepo) UpdatePromoCode(_ context.Context, params repository.UpdatePromoCodeParams) (domain.PromoCode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.promoCodes[params.ID]
	if !ok {
		return domain.PromoCode{}, domain.ErrPromoNotFound
	}
	if params.SetIsActive {
		p.IsActive = params.IsActive
	}
	if params.SetMaxUses {
		p.MaxUses = params.MaxUses
	}
	if params.SetExpiresAt {
		p.ExpiresAt = params.ExpiresAt
	}
	r.promoCodes[p.ID] = p
	return p, nil
}
func (r *simpleRepo) SetEventCapacity(_ context.Context, eventID uuid.UUID, maxCapacity *int) (domain.EventCapacity, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.eventCapacities == nil {
		r.eventCapacities = make(map[uuid.UUID]int)
	}
	if maxCapacity == nil {
		delete(r.eventCapacities, eventID)
	} else {
		r.eventCapacities[eventID] = *maxCapacity
	}
	return r.capacityLocked(eventID), nil
}
func (r *simpleRepo) GetEventCapacity(_ context.Context, eventID uuid.UUID) (domain.EventCapacity, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.capacityLocked(eventID), nil
}
func (r *simpleRepo) capacityLocked(eventID uuid.UUID) domain.EventCapacity {
	sold := 0
	for _, tt := range r.ticketTypes {
		if tt.EventID == eventID {
			sold += tt.SoldCount
		}
	}
	capVal, ok := r.eventCapacities[eventID]
	if !ok {
		return domain.EventCapacity{EventID: eventID, TotalSold: sold}
	}
	rem := max(0, capVal-sold)
	return domain.EventCapacity{EventID: eventID, MaxCapacity: &capVal, TotalSold: sold, Remaining: &rem}
}
func (r *simpleRepo) ReserveAndCreateTicket(_ context.Context, params repository.ReserveTicketParams) (repository.ReserveTicketResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tt, ok := r.ticketTypes[params.TicketTypeID]
	if !ok {
		return repository.ReserveTicketResult{}, domain.ErrNotFound
	}
	now := time.Now().UTC()
	if tt.SalesStartsAt != nil && now.Before(*tt.SalesStartsAt) {
		return repository.ReserveTicketResult{}, domain.ErrSalesNotStarted
	}
	if tt.SalesEndsAt != nil && now.After(*tt.SalesEndsAt) {
		return repository.ReserveTicketResult{}, domain.ErrSalesEnded
	}
	if tt.MaxPerUser != nil {
		owned := 0
		for _, existing := range r.tickets {
			if existing.TicketTypeID == tt.ID && existing.UserID == params.UserID && existing.Status != domain.TicketStatusCancelled {
				owned++
			}
		}
		if owned >= *tt.MaxPerUser {
			return repository.ReserveTicketResult{}, domain.ErrPerUserLimitReached
		}
	}
	if maxCap, ok := r.eventCapacities[params.EventID]; ok {
		totalSold := 0
		for _, other := range r.ticketTypes {
			if other.EventID == params.EventID {
				totalSold += other.SoldCount
			}
		}
		if totalSold >= maxCap {
			return repository.ReserveTicketResult{}, domain.ErrEventCapacityReached
		}
	}
	if tt.SoldCount >= tt.Quota {
		return repository.ReserveTicketResult{}, domain.ErrSoldOut
	}
	var promoCodeID *uuid.UUID
	discountMinor := int64(0)
	finalPriceMinor := tt.PriceMinor
	if code := strings.ToUpper(strings.TrimSpace(params.PromoCode)); code != "" {
		var found *domain.PromoCode
		for _, p := range r.promoCodes {
			if p.EventID == params.EventID && p.Code == code {
				cp := p
				found = &cp
				break
			}
		}
		if found == nil {
			return repository.ReserveTicketResult{}, domain.ErrPromoNotFound
		}
		if !found.IsActive {
			return repository.ReserveTicketResult{}, domain.ErrPromoInactive
		}
		if found.ExpiresAt != nil && now.After(*found.ExpiresAt) {
			return repository.ReserveTicketResult{}, domain.ErrPromoExpired
		}
		if found.MaxUses != nil && found.UsedCount >= *found.MaxUses {
			return repository.ReserveTicketResult{}, domain.ErrPromoQuotaExceeded
		}
		discountMinor, finalPriceMinor = domain.ComputeDiscount(tt.PriceMinor, found.DiscountType, found.DiscountValue)
		found.UsedCount++
		r.promoCodes[found.ID] = *found
		idCopy := found.ID
		promoCodeID = &idCopy
	}
	tt.SoldCount++
	tt.Remaining = tt.Quota - tt.SoldCount
	r.ticketTypes[tt.ID] = tt
	id := uuid.New()
	status := domain.TicketStatusPendingPayment
	paymentChannel := domain.PaymentChannelOnline
	var qrPtr *string
	if finalPriceMinor == 0 {
		tok, err := params.GenerateQR(id, params.EventID)
		if err != nil {
			return repository.ReserveTicketResult{}, err
		}
		status = domain.TicketStatusIssued
		paymentChannel = domain.PaymentChannelFree
		qrPtr = &tok
		r.byQR[tok] = id
	}
	finalCopy := finalPriceMinor
	t := domain.Ticket{
		ID:              id,
		EventID:         params.EventID,
		TicketTypeID:    tt.ID,
		TicketTypeName:  tt.Name,
		TicketTypePrice: tt.PriceMinor,
		Currency:        tt.Currency,
		Section:         tt.Section,
		Perks:           tt.Perks,
		BadgeLabel:      tt.BadgeLabel,
		UserID:          params.UserID,
		IdempotencyKey:  params.IdempotencyKey,
		AttendeeName:    params.AttendeeName,
		AttendeeEmail:   params.AttendeeEmail,
		AttendeeCompany: params.AttendeeCompany,
		AttendeeTitle:   params.AttendeeTitle,
		PaymentChannel:  paymentChannel,
		PromoCodeID:     promoCodeID,
		DiscountMinor:   discountMinor,
		FinalPriceMinor: &finalCopy,
		Status:          status,
		QRToken:         qrPtr,
	}
	r.tickets[id] = t
	return repository.ReserveTicketResult{Ticket: t, TicketType: tt, FinalPriceMinor: finalPriceMinor}, nil
}
func (r *simpleRepo) SetPaymentID(_ context.Context, id, paymentID uuid.UUID) (domain.Ticket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.tickets[id]
	pid := paymentID
	t.PaymentID = &pid
	r.tickets[id] = t
	return t, nil
}
func (r *simpleRepo) GetTicketByID(_ context.Context, id uuid.UUID) (domain.Ticket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tickets[id]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	return t, nil
}
func (r *simpleRepo) ListUserTickets(_ context.Context, userID uuid.UUID) ([]domain.Ticket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.Ticket, 0)
	for _, t := range r.tickets {
		if t.UserID == userID {
			out = append(out, t)
		}
	}
	return out, nil
}
func (r *simpleRepo) MarkTicketIssued(_ context.Context, id uuid.UUID, gen func(uuid.UUID, uuid.UUID) (string, error)) (domain.Ticket, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tickets[id]
	if !ok {
		return domain.Ticket{}, false, domain.ErrNotFound
	}
	if t.Status == domain.TicketStatusIssued {
		return t, false, nil
	}
	tok, err := gen(t.ID, t.EventID)
	if err != nil {
		return domain.Ticket{}, false, err
	}
	t.Status = domain.TicketStatusIssued
	t.QRToken = &tok
	r.tickets[id] = t
	r.byQR[tok] = id
	return t, true, nil
}
func (r *simpleRepo) CancelTicketAndReleaseQuota(_ context.Context, id uuid.UUID) (domain.Ticket, error) {
	return r.tickets[id], nil
}
func (r *simpleRepo) CancelIssuedTicket(_ context.Context, params repository.CancelIssuedTicketParams) (domain.Ticket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tickets[params.TicketID]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	switch t.Status {
	case domain.TicketStatusCancelled:
		return domain.Ticket{}, domain.ErrTicketAlreadyCancelled
	case domain.TicketStatusCheckedIn:
		return domain.Ticket{}, domain.ErrCannotCancelCheckedInTicket
	case domain.TicketStatusIssued:
	default:
		return domain.Ticket{}, domain.ErrInvalidState
	}
	tt := r.ticketTypes[t.TicketTypeID]
	if tt.SoldCount > 0 {
		tt.SoldCount--
		tt.Remaining = tt.Quota - tt.SoldCount
		r.ticketTypes[tt.ID] = tt
	}
	if t.PromoCodeID != nil {
		if p, exists := r.promoCodes[*t.PromoCodeID]; exists && p.UsedCount > 0 {
			p.UsedCount--
			r.promoCodes[p.ID] = p
		}
	}
	now := time.Now().UTC()
	by := params.CancelledByUserID
	t.Status = domain.TicketStatusCancelled
	t.CancelledAt = &now
	t.CancelledByUserID = &by
	t.CancellationReason = params.Reason
	t.RefundID = params.RefundID
	r.tickets[t.ID] = t
	return t, nil
}
func (r *simpleRepo) CheckInByQRToken(ctx context.Context, qr string, eventID uuid.UUID) (domain.CheckinBadge, error) {
	return r.CheckInByQRTokenAt(ctx, qr, eventID, nil)
}
func (r *simpleRepo) CheckInByQRTokenAt(_ context.Context, qr string, eventID uuid.UUID, checkedInAt *time.Time) (domain.CheckinBadge, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.byQR[qr]
	if !ok {
		return domain.CheckinBadge{}, domain.ErrNotFound
	}
	t := r.tickets[id]
	if t.EventID != eventID {
		return domain.CheckinBadge{}, domain.ErrNotFound
	}
	if t.Status == domain.TicketStatusCheckedIn {
		return domain.CheckinBadge{}, domain.ErrAlreadyCheckedIn
	}
	if t.Status != domain.TicketStatusIssued {
		return domain.CheckinBadge{}, domain.ErrInvalidState
	}
	ts := time.Now().UTC()
	if checkedInAt != nil {
		ts = checkedInAt.UTC()
	}
	t.Status = domain.TicketStatusCheckedIn
	t.CheckedInAt = &ts
	r.tickets[id] = t
	return domain.CheckinBadge{
		TicketID:        t.ID,
		EventID:         t.EventID,
		AttendeeName:    t.AttendeeName,
		AttendeeEmail:   t.AttendeeEmail,
		AttendeeCompany: t.AttendeeCompany,
		AttendeeTitle:   t.AttendeeTitle,
		TicketTypeName:  t.TicketTypeName,
		Section:         t.Section,
		Perks:           t.Perks,
		BadgeLabel:      t.BadgeLabel,
		CheckedInAt:     ts,
	}, nil
}
func (r *simpleRepo) ListCheckinSnapshot(_ context.Context, eventID uuid.UUID) ([]domain.CheckinSnapshotPass, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.CheckinSnapshotPass, 0)
	for _, t := range r.tickets {
		if t.EventID != eventID || t.QRToken == nil {
			continue
		}
		if t.Status != domain.TicketStatusIssued && t.Status != domain.TicketStatusCheckedIn {
			continue
		}
		perks := t.Perks
		if perks == nil {
			perks = []string{}
		}
		out = append(out, domain.CheckinSnapshotPass{
			TicketID:        t.ID,
			QRToken:         *t.QRToken,
			AttendeeName:    t.AttendeeName,
			AttendeeEmail:   t.AttendeeEmail,
			AttendeeCompany: t.AttendeeCompany,
			AttendeeTitle:   t.AttendeeTitle,
			TicketTypeName:  t.TicketTypeName,
			BadgeLabel:      t.BadgeLabel,
			Section:         t.Section,
			Perks:           perks,
			Status:          t.Status,
			CheckedInAt:     t.CheckedInAt,
		})
	}
	return out, nil
}
func (r *simpleRepo) ListDeskAttendees(_ context.Context, params repository.ListDeskAttendeesParams) ([]domain.DeskAttendee, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(params.Query))
	out := make([]domain.DeskAttendee, 0)
	for _, t := range r.tickets {
		if t.EventID != params.EventID {
			continue
		}
		if params.Status != nil && t.Status != *params.Status {
			continue
		}
		if q != "" {
			company := ""
			if t.AttendeeCompany != nil {
				company = *t.AttendeeCompany
			}
			if !strings.Contains(strings.ToLower(t.AttendeeName), q) &&
				!strings.Contains(strings.ToLower(t.AttendeeEmail), q) &&
				!strings.Contains(strings.ToLower(company), q) {
				continue
			}
		}
		out = append(out, domain.DeskAttendee{
			TicketID:        t.ID,
			EventID:         t.EventID,
			TicketTypeID:    t.TicketTypeID,
			AttendeeName:    t.AttendeeName,
			AttendeeEmail:   t.AttendeeEmail,
			AttendeeCompany: t.AttendeeCompany,
			AttendeeTitle:   t.AttendeeTitle,
			Status:          t.Status,
			CheckedInAt:     t.CheckedInAt,
			QRToken:         t.QRToken,
			TicketTypeName:  t.TicketTypeName,
			BadgeLabel:      t.BadgeLabel,
			Section:         t.Section,
			CreatedAt:       t.CreatedAt,
		})
	}
	return out, nil
}
func (r *simpleRepo) UpdateDeskAttendee(_ context.Context, params repository.UpdateDeskAttendeeParams) (domain.Ticket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tickets[params.TicketID]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	if t.Status == domain.TicketStatusCancelled {
		return domain.Ticket{}, domain.ErrInvalidState
	}
	if params.AttendeeName != nil {
		t.AttendeeName = *params.AttendeeName
	}
	if params.SetCompany {
		t.AttendeeCompany = params.AttendeeCompany
	}
	if params.SetTitle {
		t.AttendeeTitle = params.AttendeeTitle
	}
	r.tickets[t.ID] = t
	return t, nil
}
func (r *simpleRepo) GetOrPrintDeskBadge(_ context.Context, ticketID uuid.UUID, markCheckedIn bool) (domain.DeskBadge, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tickets[ticketID]
	if !ok {
		return domain.DeskBadge{}, false, domain.ErrNotFound
	}
	if t.Status != domain.TicketStatusIssued && t.Status != domain.TicketStatusCheckedIn {
		return domain.DeskBadge{}, false, domain.ErrInvalidState
	}
	reprint := t.Status == domain.TicketStatusCheckedIn
	markedNow := false
	if t.Status == domain.TicketStatusIssued && markCheckedIn {
		now := time.Now().UTC()
		t.Status = domain.TicketStatusCheckedIn
		t.CheckedInAt = &now
		r.tickets[t.ID] = t
		markedNow = true
	}
	return domain.DeskBadge{
		TicketID:        t.ID,
		EventID:         t.EventID,
		AttendeeName:    t.AttendeeName,
		AttendeeEmail:   t.AttendeeEmail,
		AttendeeCompany: t.AttendeeCompany,
		AttendeeTitle:   t.AttendeeTitle,
		TicketTypeName:  t.TicketTypeName,
		BadgeLabel:      t.BadgeLabel,
		Section:         t.Section,
		Perks:           t.Perks,
		QRToken:         t.QRToken,
		CheckedInAt:     t.CheckedInAt,
		PaymentChannel:  t.PaymentChannel,
		Reprint:         reprint,
	}, markedNow, nil
}
func (r *simpleRepo) CreateWalkInTicket(_ context.Context, params repository.CreateWalkInTicketParams) (repository.CreateWalkInTicketResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.tickets {
		if existing.IdempotencyKey == params.IdempotencyKey {
			if existing.EventID != params.EventID {
				return repository.CreateWalkInTicketResult{}, domain.ErrIdempotencyConflict
			}
			return repository.CreateWalkInTicketResult{
				Ticket: existing,
				Badge: domain.DeskBadge{
					TicketID:        existing.ID,
					EventID:         existing.EventID,
					AttendeeName:    existing.AttendeeName,
					AttendeeEmail:   existing.AttendeeEmail,
					AttendeeCompany: existing.AttendeeCompany,
					AttendeeTitle:   existing.AttendeeTitle,
					TicketTypeName:  existing.TicketTypeName,
					BadgeLabel:      existing.BadgeLabel,
					Section:         existing.Section,
					Perks:           existing.Perks,
					QRToken:         existing.QRToken,
					CheckedInAt:     existing.CheckedInAt,
					PaymentChannel:  existing.PaymentChannel,
					Reprint:         false,
				},
				AlreadyExists: true,
			}, nil
		}
	}
	tt, ok := r.ticketTypes[params.TicketTypeID]
	if !ok || tt.EventID != params.EventID {
		return repository.CreateWalkInTicketResult{}, domain.ErrNotFound
	}
	if tt.PriceMinor == 0 && params.PaymentMethod != domain.PaymentChannelFree {
		return repository.CreateWalkInTicketResult{}, domain.ErrInvalidInput
	}
	if tt.PriceMinor > 0 && params.PaymentMethod != domain.PaymentChannelCash && params.PaymentMethod != domain.PaymentChannelPOS {
		return repository.CreateWalkInTicketResult{}, domain.ErrInvalidInput
	}
	if tt.SoldCount >= tt.Quota {
		return repository.CreateWalkInTicketResult{}, domain.ErrSoldOut
	}
	tt.SoldCount++
	tt.Remaining = tt.Quota - tt.SoldCount
	r.ticketTypes[tt.ID] = tt

	id := uuid.New()
	tok, err := params.GenerateQR(id, params.EventID)
	if err != nil {
		return repository.CreateWalkInTicketResult{}, err
	}
	now := time.Now().UTC()
	status := domain.TicketStatusIssued
	var checkedInAt *time.Time
	if params.MarkCheckedIn {
		status = domain.TicketStatusCheckedIn
		checkedInAt = &now
	}
	opID := params.OperatorUserID
	t := domain.Ticket{
		ID:              id,
		EventID:         params.EventID,
		TicketTypeID:    tt.ID,
		TicketTypeName:  tt.Name,
		TicketTypePrice: tt.PriceMinor,
		Currency:        tt.Currency,
		Section:         tt.Section,
		Perks:           tt.Perks,
		BadgeLabel:      tt.BadgeLabel,
		UserID:          params.OperatorUserID,
		IdempotencyKey:  params.IdempotencyKey,
		AttendeeName:    params.AttendeeName,
		AttendeeEmail:   params.AttendeeEmail,
		AttendeeCompany: params.AttendeeCompany,
		AttendeeTitle:   params.AttendeeTitle,
		PaymentChannel:  params.PaymentMethod,
		IssuedByUserID:  &opID,
		Status:          status,
		QRToken:         &tok,
		CheckedInAt:     checkedInAt,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	r.tickets[id] = t
	r.byQR[tok] = id
	return repository.CreateWalkInTicketResult{
		Ticket:     t,
		TicketType: tt,
		Badge: domain.DeskBadge{
			TicketID:        t.ID,
			EventID:         t.EventID,
			AttendeeName:    t.AttendeeName,
			AttendeeEmail:   t.AttendeeEmail,
			AttendeeCompany: t.AttendeeCompany,
			AttendeeTitle:   t.AttendeeTitle,
			TicketTypeName:  t.TicketTypeName,
			BadgeLabel:      t.BadgeLabel,
			Section:         t.Section,
			Perks:           t.Perks,
			QRToken:         t.QRToken,
			CheckedInAt:     t.CheckedInAt,
			PaymentChannel:  t.PaymentChannel,
			Reprint:         false,
		},
	}, nil
}
func (r *simpleRepo) IssueExhibitorPass(_ context.Context, _ repository.IssueExhibitorPassParams) (repository.IssueExhibitorPassResult, error) {
	return repository.IssueExhibitorPassResult{}, nil
}
func (r *simpleRepo) JoinWaitlist(_ context.Context, params repository.JoinWaitlistParams) (domain.WaitlistEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tt, ok := r.ticketTypes[params.TicketTypeID]
	if !ok {
		return domain.WaitlistEntry{}, domain.ErrNotFound
	}
	if tt.SoldCount < tt.Quota {
		return domain.WaitlistEntry{}, domain.ErrTierNotSoldOut
	}
	waitingCount := 0
	for _, w := range r.waitlist {
		if w.TicketTypeID == params.TicketTypeID && w.Status == domain.WaitlistStatusWaiting {
			if w.UserID == params.UserID {
				return domain.WaitlistEntry{}, domain.ErrAlreadyOnWaitlist
			}
			waitingCount++
		}
	}
	pos := waitingCount + 1
	e := domain.WaitlistEntry{
		ID:             uuid.New(),
		EventID:        tt.EventID,
		TicketTypeID:   tt.ID,
		TicketTypeName: tt.Name,
		UserID:         params.UserID,
		AttendeeName:   params.AttendeeName,
		AttendeeEmail:  params.AttendeeEmail,
		Status:         domain.WaitlistStatusWaiting,
		Position:       &pos,
		CreatedAt:      time.Now().UTC(),
	}
	r.waitlist = append(r.waitlist, e)
	return e, nil
}
func (r *simpleRepo) LeaveWaitlist(_ context.Context, ticketTypeID, userID uuid.UUID) (domain.WaitlistEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.waitlist {
		if r.waitlist[i].TicketTypeID == ticketTypeID && r.waitlist[i].UserID == userID && r.waitlist[i].Status == domain.WaitlistStatusWaiting {
			r.waitlist[i].Status = domain.WaitlistStatusCancelled
			r.waitlist[i].Position = nil
			return r.waitlist[i], nil
		}
	}
	return domain.WaitlistEntry{}, domain.ErrNotFound
}
func (r *simpleRepo) ListMyWaitlist(_ context.Context, userID uuid.UUID) ([]domain.WaitlistEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.WaitlistEntry, 0)
	for _, w := range r.waitlist {
		if w.UserID == userID && (w.Status == domain.WaitlistStatusWaiting || w.Status == domain.WaitlistStatusNotified) {
			out = append(out, w)
		}
	}
	return out, nil
}
func (r *simpleRepo) ListEventWaitlist(_ context.Context, eventID uuid.UUID) ([]domain.WaitlistEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.WaitlistEntry, 0)
	for _, w := range r.waitlist {
		if w.EventID == eventID {
			out = append(out, w)
		}
	}
	return out, nil
}
func (r *simpleRepo) ClaimNextWaitlistEntry(_ context.Context, ticketTypeID uuid.UUID) (*domain.WaitlistEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.waitlist {
		if r.waitlist[i].TicketTypeID == ticketTypeID && r.waitlist[i].Status == domain.WaitlistStatusWaiting {
			now := time.Now().UTC()
			r.waitlist[i].Status = domain.WaitlistStatusNotified
			r.waitlist[i].NotifiedAt = &now
			r.waitlist[i].Position = nil
			cp := r.waitlist[i]
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *simpleRepo) GetEventSummary(_ context.Context, eventID uuid.UUID) (domain.EventSummaryReport, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	report := domain.EventSummaryReport{
		EventID:         eventID,
		Currency:        "TRY",
		Tiers:           make([]domain.TierSummaryItem, 0),
		PaymentChannels: make([]domain.PaymentChannelSummaryItem, 0),
	}
	for _, t := range r.tickets {
		if t.EventID != eventID {
			continue
		}
		if t.Status == domain.TicketStatusIssued || t.Status == domain.TicketStatusCheckedIn {
			report.TotalActiveTickets++
			if t.Status == domain.TicketStatusCheckedIn {
				report.TotalCheckedIn++
			}
			if t.FinalPriceMinor != nil {
				report.NetRevenueMinor += *t.FinalPriceMinor
			}
			report.TotalDiscountMinor += t.DiscountMinor
		} else if t.Status == domain.TicketStatusCancelled {
			report.TotalCancelled++
		}
	}
	report.GrossRevenueMinor = report.NetRevenueMinor + report.TotalDiscountMinor
	return report, nil
}
func (r *simpleRepo) ListEventAttendeesForExport(_ context.Context, params repository.ExportEventAttendeesParams) ([]domain.AttendeeExportRow, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.AttendeeExportRow, 0)
	for _, t := range r.tickets {
		if t.EventID != params.EventID {
			continue
		}
		if params.Status != nil && t.Status != *params.Status {
			continue
		}
		if params.TicketTypeID != nil && t.TicketTypeID != *params.TicketTypeID {
			continue
		}
		if params.PaymentChannel != nil && t.PaymentChannel != *params.PaymentChannel {
			continue
		}
		finalMinor := int64(0)
		if t.FinalPriceMinor != nil {
			finalMinor = *t.FinalPriceMinor
		}
		cur := t.Currency
		if cur == "" {
			cur = "TRY"
		}
		out = append(out, domain.AttendeeExportRow{
			TicketID:        t.ID,
			AttendeeName:    t.AttendeeName,
			AttendeeEmail:   t.AttendeeEmail,
			AttendeeCompany: t.AttendeeCompany,
			AttendeeTitle:   t.AttendeeTitle,
			TicketType:      t.TicketTypeName,
			BadgeLabel:      t.BadgeLabel,
			Section:         t.Section,
			Status:          t.Status,
			PaymentChannel:  t.PaymentChannel,
			DiscountMinor:   t.DiscountMinor,
			FinalPriceMinor: finalMinor,
			Currency:        cur,
			CheckedInAt:     t.CheckedInAt,
			CreatedAt:       t.CreatedAt,
		})
	}
	return out, nil
}
func (r *simpleRepo) CreateWebhookEndpoint(_ context.Context, ep domain.WebhookEndpoint) (domain.WebhookEndpoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.webhooks == nil {
		r.webhooks = make(map[uuid.UUID]domain.WebhookEndpoint)
	}
	if ep.ID == uuid.Nil {
		ep.ID = uuid.New()
	}
	now := time.Now().UTC()
	ep.CreatedAt = now
	ep.UpdatedAt = now
	r.webhooks[ep.ID] = ep
	return ep, nil
}
func (r *simpleRepo) ListWebhookEndpoints(_ context.Context, eventID uuid.UUID) ([]domain.WebhookEndpoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.WebhookEndpoint, 0)
	for _, ep := range r.webhooks {
		if ep.EventID == eventID {
			out = append(out, ep)
		}
	}
	return out, nil
}
func (r *simpleRepo) GetWebhookEndpointByID(_ context.Context, webhookID uuid.UUID) (domain.WebhookEndpoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ep, ok := r.webhooks[webhookID]
	if !ok {
		return domain.WebhookEndpoint{}, domain.ErrNotFound
	}
	return ep, nil
}
func (r *simpleRepo) UpdateWebhookEndpoint(_ context.Context, params repository.UpdateWebhookEndpointParams) (domain.WebhookEndpoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ep, ok := r.webhooks[params.ID]
	if !ok {
		return domain.WebhookEndpoint{}, domain.ErrNotFound
	}
	if params.SetURL {
		ep.URL = params.URL
	}
	if params.SetDescription {
		ep.Description = params.Description
	}
	if params.SetSubscribedEvents {
		ep.SubscribedEvents = params.SubscribedEvents
	}
	if params.SetIsActive {
		ep.IsActive = params.IsActive
	}
	r.webhooks[ep.ID] = ep
	return ep, nil
}
func (r *simpleRepo) DeleteWebhookEndpoint(_ context.Context, webhookID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.webhooks[webhookID]; !ok {
		return domain.ErrNotFound
	}
	delete(r.webhooks, webhookID)
	return nil
}
func (r *simpleRepo) ListActiveWebhooksForEventType(_ context.Context, eventID uuid.UUID, eventType string) ([]domain.WebhookEndpoint, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.WebhookEndpoint, 0)
	for _, ep := range r.webhooks {
		if ep.EventID == eventID && ep.IsActive {
			for _, sub := range ep.SubscribedEvents {
				if sub == eventType {
					out = append(out, ep)
					break
				}
			}
		}
	}
	return out, nil
}
func (r *simpleRepo) RecordWebhookDelivery(_ context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.webhookDeliveries = append(r.webhookDeliveries, d)
	return d, nil
}
func (r *simpleRepo) ListWebhookDeliveries(_ context.Context, webhookID uuid.UUID, limit int) ([]domain.WebhookDelivery, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.WebhookDelivery, 0)
	for i := len(r.webhookDeliveries) - 1; i >= 0; i-- {
		if r.webhookDeliveries[i].WebhookEndpointID == webhookID {
			out = append(out, r.webhookDeliveries[i])
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func generateTestRSA(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	return priv, pubPEM
}

func signTestJWT(t *testing.T, priv *rsa.PrivateKey, userID uuid.UUID, role domain.UserRole, eventID *uuid.UUID) string {
	t.Helper()
	now := time.Now()
	claims := jwt.MapClaims{
		"sub":      userID.String(),
		"email":    string(role) + "@xhibia.test",
		"role":     string(role),
		"event_id": nil,
		"iss":      "xhibia-auth",
		"iat":      now.Unix(),
		"exp":      now.Add(15 * time.Minute).Unix(),
	}
	if eventID != nil {
		claims["event_id"] = eventID.String()
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := tok.SignedString(priv)
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return signed
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return b
}

func TestHTTPHandlersHealthRBACAndKioskDoubleScan(t *testing.T) {
	priv, pubPEM := generateTestRSA(t)

	var keyFetches atomic.Int32
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		keyFetches.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{
			"algorithm":  "RS256",
			"issuer":     "xhibia-auth",
			"public_key": pubPEM,
		}); err != nil {
			t.Errorf("encode pubkey: %v", err)
		}
	}))
	defer authServer.Close()

	verifier := auth.NewVerifier("xhibia-auth", authServer.URL, "", time.Hour, 2*time.Second)
	repo := &simpleRepo{
		ticketTypes:     make(map[uuid.UUID]domain.TicketType),
		eventCapacities: make(map[uuid.UUID]int),
		tickets:         make(map[uuid.UUID]domain.Ticket),
		byQR:            make(map[string]uuid.UUID),
	}
	checkin := &simpleCheckin{locks: make(map[string]bool), done: make(map[string]bool)}
	promMetrics := metrics.New()
	svc := service.NewTicketingService(repo, mockPayments{}, noopPublisher{}, checkin, "qr-secret", nil).WithMetrics(promMetrics)
	h := handler.NewHandler(svc, okPinger{}, okPinger{}, okPinger{}, nil)
	router := handler.NewRouter(h, verifier, promMetrics)

	// 1. Health check returns 200 OK.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", rec.Code)
	}

	eventID := uuid.New()
	organizerToken := signTestJWT(t, priv, uuid.New(), domain.RoleOrganizer, &eventID)
	visitorToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)
	kioskToken := signTestJWT(t, priv, uuid.New(), domain.RoleKiosk, &eventID)

	// 2. Visitor cannot create ticket types (403); organizer can (201).
	createBody := mustMarshal(t, map[string]any{
		"event_id":    eventID.String(),
		"name":        "Free Early Bird",
		"price_minor": 0,
		"currency":    "TRY",
		"quota":       5,
		"section":     "Front Stage",
		"perks":       []string{"Fast Track", "Lounge Access"},
		"badge_label": "VIP",
	})

	reqForbidden := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(createBody))
	reqForbidden.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqForbidden)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for visitor creating ticket type, got %d", rec.Code)
	}

	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(createBody))
	reqCreate.Header.Set("Authorization", "Bearer "+organizerToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqCreate)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating ticket type, got %d: %s", rec.Code, rec.Body.String())
	}

	var ttResp struct {
		Data domain.TicketType `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ttResp); err != nil {
		t.Fatalf("decode ticket type response: %v", err)
	}
	if ttResp.Data.Section == nil || *ttResp.Data.Section != "Front Stage" ||
		ttResp.Data.BadgeLabel == nil || *ttResp.Data.BadgeLabel != "VIP" ||
		len(ttResp.Data.Perks) != 2 {
		t.Fatalf("expected ticket type segment metadata in POST response, got %+v", ttResp.Data)
	}

	// 3. Public GET /api/v1/tickets/types?event_id=... works without JWT.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tickets/types?event_id="+eventID.String(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 listing ticket types, got %d", rec.Code)
	}
	var listTTResp struct {
		Data []domain.TicketType `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listTTResp); err != nil {
		t.Fatalf("decode list ticket types response: %v", err)
	}
	if len(listTTResp.Data) != 1 || listTTResp.Data[0].BadgeLabel == nil || *listTTResp.Data[0].BadgeLabel != "VIP" {
		t.Fatalf("expected segment metadata in GET /tickets/types, got %+v", listTTResp.Data)
	}

	// 4. Visitor purchases free ticket -> 201 with QR token.
	purchaseBody := mustMarshal(t, map[string]any{
		"event_id":        eventID.String(),
		"ticket_type_id":  ttResp.Data.ID.String(),
		"attendee_name":   "Jane Doe",
		"attendee_email":  "jane@xhibia.test",
		"idempotency_key": "http-purchase-1",
	})
	reqBuy := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/purchase", bytes.NewReader(purchaseBody))
	reqBuy.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqBuy)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 purchasing ticket, got %d: %s", rec.Code, rec.Body.String())
	}

	var ticketResp struct {
		Data domain.Ticket `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ticketResp); err != nil {
		t.Fatalf("decode ticket response: %v", err)
	}
	if ticketResp.Data.QRToken == nil {
		t.Fatalf("expected qr_token on free issued ticket")
	}

	// 5. Kiosk scans QR: first scan -> 200 OK, second scan -> 409 Conflict (already_checked_in).
	scanBody := mustMarshal(t, map[string]any{
		"qr_token": *ticketResp.Data.QRToken,
		"event_id": eventID.String(),
	})

	reqScan1 := httptest.NewRequest(http.MethodPost, "/api/v1/checkin/scan", bytes.NewReader(scanBody))
	reqScan1.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqScan1)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on first scan, got %d: %s", rec.Code, rec.Body.String())
	}
	var scanResp struct {
		Data domain.CheckinBadge `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &scanResp); err != nil {
		t.Fatalf("decode checkin badge response: %v", err)
	}
	if scanResp.Data.BadgeLabel == nil || *scanResp.Data.BadgeLabel != "VIP" ||
		scanResp.Data.Section == nil || *scanResp.Data.Section != "Front Stage" ||
		len(scanResp.Data.Perks) != 2 {
		t.Fatalf("expected segment metadata in checkin scan response, got %+v", scanResp.Data)
	}

	reqScan2 := httptest.NewRequest(http.MethodPost, "/api/v1/checkin/scan", bytes.NewReader(scanBody))
	reqScan2.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqScan2)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on second scan, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode conflict response: %v", err)
	}
	if errResp["error"] != "already_checked_in" {
		t.Fatalf("expected error=already_checked_in, got %q", errResp["error"])
	}

	// Public key was fetched once and cached locally across all authenticated requests.
	if keyFetches.Load() != 1 {
		t.Fatalf("expected 1 public-key HTTP fetch, got %d", keyFetches.Load())
	}

	// 6. Prometheus /metrics exposes HTTP and custom business counters with expected values.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /metrics, got %d", rec.Code)
	}
	metricsBody := rec.Body.String()
	for _, want := range []string{
		`xhibia_http_requests_total{method="POST",route="/api/v1/checkin/scan",status="200"} 1`,
		`xhibia_http_requests_total{method="POST",route="/api/v1/checkin/scan",status="409"} 1`,
		`xhibia_http_request_duration_seconds_bucket`,
		`xhibia_tickets_issued_total{type="free"} 1`,
		`xhibia_checkin_scans_total{result="success"} 1`,
		`xhibia_checkin_scans_total{result="duplicate"} 1`,
	} {
		if !strings.Contains(metricsBody, want) {
			t.Fatalf("expected /metrics to contain %q, got:\n%s", want, metricsBody)
		}
	}

	// 7. PUT/GET /api/v1/tickets/events/{event_id}/capacity + 400 sales_not_started + 409 per_user_limit_reached.
	capReqBody := mustMarshal(t, map[string]any{"max_capacity": 10})
	reqSetCap := httptest.NewRequest(http.MethodPut, "/api/v1/tickets/events/"+eventID.String()+"/capacity", bytes.NewReader(capReqBody))
	reqSetCap.Header.Set("Authorization", "Bearer "+organizerToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqSetCap)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 setting event capacity, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tickets/events/"+eventID.String()+"/capacity", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 getting event capacity, got %d: %s", rec.Code, rec.Body.String())
	}
	var capResp struct {
		Data domain.EventCapacity `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &capResp); err != nil {
		t.Fatalf("decode capacity response: %v", err)
	}
	if capResp.Data.MaxCapacity == nil || *capResp.Data.MaxCapacity != 10 || capResp.Data.TotalSold != 1 || capResp.Data.Remaining == nil || *capResp.Data.Remaining != 9 {
		t.Fatalf("unexpected capacity payload: %+v", capResp.Data)
	}

	// Future tier returns 400 sales_not_started.
	futureBody := mustMarshal(t, map[string]any{
		"event_id":        eventID.String(),
		"name":            "Upcoming Release",
		"price_minor":     0,
		"currency":        "TRY",
		"quota":           5,
		"sales_starts_at": time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339),
	})
	reqFutureTT := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(futureBody))
	reqFutureTT.Header.Set("Authorization", "Bearer "+organizerToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqFutureTT)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating future tier, got %d: %s", rec.Code, rec.Body.String())
	}
	var futureTTResp struct {
		Data domain.TicketType `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &futureTTResp); err != nil {
		t.Fatalf("decode future tier: %v", err)
	}
	buyFuture := mustMarshal(t, map[string]any{
		"event_id":        eventID.String(),
		"ticket_type_id":  futureTTResp.Data.ID.String(),
		"attendee_name":   "Too Early",
		"attendee_email":  "early@xhibia.test",
		"idempotency_key": "http-future-buy",
	})
	reqBuyFuture := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/purchase", bytes.NewReader(buyFuture))
	reqBuyFuture.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqBuyFuture)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 sales_not_started, got %d: %s", rec.Code, rec.Body.String())
	}
	var futureErr map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &futureErr); err != nil || futureErr["error"] != "sales_not_started" {
		t.Fatalf("expected error=sales_not_started, got %v (%v)", futureErr, err)
	}

	// 8. Desk API: RBAC (visitor -> 403), search, attendee update, and badge reprint.
	reqDeskForbidden := httptest.NewRequest(http.MethodGet, "/api/v1/desk/events/"+eventID.String()+"/attendees", nil)
	reqDeskForbidden.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqDeskForbidden)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for visitor accessing desk attendees, got %d", rec.Code)
	}

	reqDeskList := httptest.NewRequest(http.MethodGet, "/api/v1/desk/events/"+eventID.String()+"/attendees?q=jane&status=checked_in", nil)
	reqDeskList.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqDeskList)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 listing desk attendees, got %d: %s", rec.Code, rec.Body.String())
	}
	var deskListResp struct {
		Data []domain.DeskAttendee `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &deskListResp); err != nil || len(deskListResp.Data) != 1 {
		t.Fatalf("expected 1 desk attendee, got %+v (%v)", deskListResp.Data, err)
	}

	patchBody := mustMarshal(t, map[string]any{
		"attendee_company": "Xhibia Corp",
		"attendee_title":   "Director",
	})
	reqDeskPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/desk/tickets/"+ticketResp.Data.ID.String()+"/attendee", bytes.NewReader(patchBody))
	reqDeskPatch.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqDeskPatch)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 updating desk attendee, got %d: %s", rec.Code, rec.Body.String())
	}

	reqDeskBadge := httptest.NewRequest(http.MethodPost, "/api/v1/desk/tickets/"+ticketResp.Data.ID.String()+"/badge", bytes.NewReader([]byte(`{"mark_checked_in":true}`)))
	reqDeskBadge.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqDeskBadge)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 reprinting desk badge, got %d: %s", rec.Code, rec.Body.String())
	}
	var deskBadgeResp struct {
		Data domain.DeskBadge `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &deskBadgeResp); err != nil || !deskBadgeResp.Data.Reprint ||
		deskBadgeResp.Data.AttendeeCompany == nil || *deskBadgeResp.Data.AttendeeCompany != "Xhibia Corp" {
		t.Fatalf("expected reprint=true with updated company, got %+v (%v)", deskBadgeResp.Data, err)
	}

	// 9. Walk-in Box Office Sale: visitor -> 403, kiosk -> 201 Created with payment_channel and checked_in_at.
	paidTTBody := mustMarshal(t, map[string]any{
		"event_id":    eventID.String(),
		"name":        "Door VIP",
		"price_minor": 50000,
		"currency":    "TRY",
		"quota":       5,
		"badge_label": "VIP",
		"section":     "Main Floor",
	})
	reqPaidTT := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(paidTTBody))
	reqPaidTT.Header.Set("Authorization", "Bearer "+organizerToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqPaidTT)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating paid tier, got %d: %s", rec.Code, rec.Body.String())
	}
	var paidTTResp struct {
		Data domain.TicketType `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &paidTTResp); err != nil {
		t.Fatalf("decode paid tier: %v", err)
	}

	walkInBody := mustMarshal(t, map[string]any{
		"event_id":         eventID.String(),
		"ticket_type_id":   paidTTResp.Data.ID.String(),
		"attendee_name":    "Walkin Guest",
		"attendee_email":   "walkin@xhibia.test",
		"attendee_company": "Door Co",
		"attendee_title":   "Buyer",
		"payment_method":   "cash",
		"idempotency_key":  "http-walkin-1",
	})
	reqWalkInForbidden := httptest.NewRequest(http.MethodPost, "/api/v1/desk/walk-in", bytes.NewReader(walkInBody))
	reqWalkInForbidden.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqWalkInForbidden)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for visitor calling walk-in, got %d", rec.Code)
	}

	reqWalkIn := httptest.NewRequest(http.MethodPost, "/api/v1/desk/walk-in", bytes.NewReader(walkInBody))
	reqWalkIn.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqWalkIn)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating walk-in ticket, got %d: %s", rec.Code, rec.Body.String())
	}
	var walkInResp struct {
		Data domain.DeskBadge `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &walkInResp); err != nil {
		t.Fatalf("decode walk-in response: %v", err)
	}
	if walkInResp.Data.PaymentChannel != domain.PaymentChannelCash ||
		walkInResp.Data.CheckedInAt == nil ||
		walkInResp.Data.Reprint ||
		walkInResp.Data.QRToken == nil {
		t.Fatalf("unexpected walk-in badge payload: %+v", walkInResp.Data)
	}
}

func TestPromoCodeEndpoints(t *testing.T) {
	priv, pubPEM := generateTestRSA(t)
	verifier := auth.NewVerifier("xhibia-auth", "", pubPEM, time.Hour, 2*time.Second)

	repo := &simpleRepo{
		ticketTypes: make(map[uuid.UUID]domain.TicketType),
		promoCodes:  make(map[uuid.UUID]domain.PromoCode),
		tickets:     make(map[uuid.UUID]domain.Ticket),
		byQR:        make(map[string]uuid.UUID),
	}
	svc := service.NewTicketingService(repo, mockPayments{}, noopPublisher{}, &simpleCheckin{
		locks: make(map[string]bool),
		done:  make(map[string]bool),
	}, "test-secret", nil)
	h := handler.NewHandler(svc, okPinger{}, okPinger{}, okPinger{}, nil)
	router := handler.NewRouter(h, verifier, metrics.New())

	eventID := uuid.New()
	orgToken := signTestJWT(t, priv, uuid.New(), domain.RoleOrganizer, &eventID)
	visitorToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)

	// Create paid tier (10000 TRY minor)
	ttBody := mustMarshal(t, map[string]any{
		"event_id":    eventID.String(),
		"name":        "VIP Ticket",
		"price_minor": 10000,
		"currency":    "TRY",
		"quota":       20,
	})
	reqTT := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(ttBody))
	reqTT.Header.Set("Authorization", "Bearer "+orgToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, reqTT)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating tier, got %d: %s", rec.Code, rec.Body.String())
	}
	var ttResp struct {
		Data domain.TicketType `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ttResp); err != nil {
		t.Fatalf("decode tier: %v", err)
	}

	// Visitor cannot create promo code -> 403
	promoBody := mustMarshal(t, map[string]any{
		"code":           "welcome20",
		"discount_type":  "percentage",
		"discount_value": 20,
		"max_uses":       1,
	})
	reqForbidden := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/events/"+eventID.String()+"/promo-codes", bytes.NewReader(promoBody))
	reqForbidden.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqForbidden)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for visitor creating promo, got %d", rec.Code)
	}

	// Organizer creates WELCOME20 -> 201
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/events/"+eventID.String()+"/promo-codes", bytes.NewReader(promoBody))
	reqCreate.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqCreate)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating promo, got %d: %s", rec.Code, rec.Body.String())
	}
	var createdPromo struct {
		Data domain.PromoCode `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createdPromo); err != nil {
		t.Fatalf("decode promo: %v", err)
	}
	if createdPromo.Data.Code != "WELCOME20" {
		t.Fatalf("expected uppercase WELCOME20, got %s", createdPromo.Data.Code)
	}

	// Duplicate -> 409 duplicate_promo_code
	reqDup := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/events/"+eventID.String()+"/promo-codes", bytes.NewReader(promoBody))
	reqDup.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqDup)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "duplicate_promo_code") {
		t.Fatalf("expected 409 duplicate_promo_code, got %d: %s", rec.Code, rec.Body.String())
	}

	// Validate -> 200 with computed discount
	valBody := mustMarshal(t, map[string]any{
		"event_id":       eventID.String(),
		"ticket_type_id": ttResp.Data.ID.String(),
		"code":           "WELCOME20",
	})
	reqVal := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/promo-codes/validate", bytes.NewReader(valBody))
	reqVal.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqVal)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 validate promo, got %d: %s", rec.Code, rec.Body.String())
	}
	var valResp struct {
		Data domain.PromoValidationResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &valResp); err != nil {
		t.Fatalf("decode validate response: %v", err)
	}
	if valResp.Data.DiscountMinor != 2000 || valResp.Data.FinalPriceMinor != 8000 {
		t.Fatalf("unexpected validation payload: %+v", valResp.Data)
	}

	// Purchase with WELCOME20 -> 201; second purchase -> 409 promo_quota_exceeded
	buy1 := mustMarshal(t, map[string]any{
		"event_id":        eventID.String(),
		"ticket_type_id":  ttResp.Data.ID.String(),
		"attendee_name":   "Alice",
		"attendee_email":  "alice@xhibia.test",
		"promo_code":      "WELCOME20",
		"idempotency_key": "http-promo-buy-1",
	})
	reqBuy1 := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/purchase", bytes.NewReader(buy1))
	reqBuy1.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqBuy1)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 purchase with promo, got %d: %s", rec.Code, rec.Body.String())
	}

	buy2 := mustMarshal(t, map[string]any{
		"event_id":        eventID.String(),
		"ticket_type_id":  ttResp.Data.ID.String(),
		"attendee_name":   "Bob",
		"attendee_email":  "bob@xhibia.test",
		"promo_code":      "WELCOME20",
		"idempotency_key": "http-promo-buy-2",
	})
	reqBuy2 := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/purchase", bytes.NewReader(buy2))
	reqBuy2.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqBuy2)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "promo_quota_exceeded") {
		t.Fatalf("expected 409 promo_quota_exceeded, got %d: %s", rec.Code, rec.Body.String())
	}

	// PATCH deactivate promo -> validate returns 400 promo_inactive
	patchBody := mustMarshal(t, map[string]any{
		"is_active": false,
		"max_uses":  nil,
	})
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/tickets/promo-codes/"+createdPromo.Data.ID.String(), bytes.NewReader(patchBody))
	reqPatch.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqPatch)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 patching promo, got %d: %s", rec.Code, rec.Body.String())
	}

	reqValInactive := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/promo-codes/validate", bytes.NewReader(valBody))
	reqValInactive.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, reqValInactive)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "promo_inactive") {
		t.Fatalf("expected 400 promo_inactive, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCancelTicketEndpointHTTPAndRBAC(t *testing.T) {
	priv, pubPEM := generateTestRSA(t)
	verifier := auth.NewVerifier("xhibia-auth", "", pubPEM, time.Hour, 2*time.Second)

	repo := &simpleRepo{
		ticketTypes:     make(map[uuid.UUID]domain.TicketType),
		eventCapacities: make(map[uuid.UUID]int),
		promoCodes:      make(map[uuid.UUID]domain.PromoCode),
		tickets:         make(map[uuid.UUID]domain.Ticket),
		byQR:            make(map[string]uuid.UUID),
	}
	svc := service.NewTicketingService(repo, mockPayments{}, noopPublisher{}, &simpleCheckin{
		locks: make(map[string]bool),
		done:  make(map[string]bool),
	}, "secret", nil)
	h := handler.NewHandler(svc, okPinger{}, okPinger{}, okPinger{}, nil)
	router := handler.NewRouter(h, verifier, metrics.New())

	eventID := uuid.New()
	orgToken := signTestJWT(t, priv, uuid.New(), domain.RoleOrganizer, &eventID)
	ownerToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)
	otherVisitorToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)

	// Create paid tier
	ttBody := mustMarshal(t, map[string]any{
		"event_id":    eventID.String(),
		"name":        "Paid Tier",
		"price_minor": 10000,
		"currency":    "TRY",
		"quota":       5,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(ttBody))
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var ttResp struct {
		Data domain.TicketType `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ttResp)

	// Purchase & finalize paid ticket
	buyBody := mustMarshal(t, map[string]any{
		"event_id":        eventID.String(),
		"ticket_type_id":  ttResp.Data.ID.String(),
		"attendee_name":   "Alice",
		"attendee_email":  "alice@xhibia.test",
		"idempotency_key": "http-cancel-buy-1",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/purchase", bytes.NewReader(buyBody))
	req.Header.Set("Authorization", "Bearer "+ownerToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var buyResp struct {
		Data domain.Ticket `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &buyResp)

	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/"+buyResp.Data.ID.String()+"/finalize", nil)
	req.Header.Set("Authorization", "Bearer "+ownerToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 finalize, got %d: %s", rec.Code, rec.Body.String())
	}

	// Other visitor -> 403 forbidden
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/"+buyResp.Data.ID.String()+"/cancel", bytes.NewReader(mustMarshal(t, map[string]any{"reason": "hack"})))
	req.Header.Set("Authorization", "Bearer "+otherVisitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for other visitor, got %d: %s", rec.Code, rec.Body.String())
	}

	// Owner cancels -> 200 with refund_id
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/"+buyResp.Data.ID.String()+"/cancel", bytes.NewReader(mustMarshal(t, map[string]any{"reason": "Cannot attend"})))
	req.Header.Set("Authorization", "Bearer "+ownerToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"cancelled"`) || !strings.Contains(rec.Body.String(), `"re_http_`) {
		t.Fatalf("expected 200 cancelled with refund_id, got %d: %s", rec.Code, rec.Body.String())
	}

	// Repeat cancel -> 409 ticket_already_cancelled
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/"+buyResp.Data.ID.String()+"/cancel", nil)
	req.Header.Set("Authorization", "Bearer "+ownerToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ticket_already_cancelled") {
		t.Fatalf("expected 409 ticket_already_cancelled, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestWaitlistEndpointsAndRBAC(t *testing.T) {
	priv, pubPEM := generateTestRSA(t)
	verifier := auth.NewVerifier("xhibia-auth", "", pubPEM, time.Hour, 2*time.Second)

	repo := &simpleRepo{
		ticketTypes:     make(map[uuid.UUID]domain.TicketType),
		eventCapacities: make(map[uuid.UUID]int),
		promoCodes:      make(map[uuid.UUID]domain.PromoCode),
		tickets:         make(map[uuid.UUID]domain.Ticket),
		byQR:            make(map[string]uuid.UUID),
	}
	svc := service.NewTicketingService(repo, mockPayments{}, noopPublisher{}, &simpleCheckin{
		locks: make(map[string]bool),
		done:  make(map[string]bool),
	}, "secret", nil)
	h := handler.NewHandler(svc, okPinger{}, okPinger{}, okPinger{}, nil)
	router := handler.NewRouter(h, verifier, metrics.New())

	eventID := uuid.New()
	orgToken := signTestJWT(t, priv, uuid.New(), domain.RoleOrganizer, &eventID)
	userAToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)
	userBToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)

	// Create tier with quota=1
	ttBody := mustMarshal(t, map[string]any{
		"event_id":    eventID.String(),
		"name":        "Tiny Tier",
		"price_minor": 0,
		"currency":    "TRY",
		"quota":       1,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(ttBody))
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var ttResp struct {
		Data domain.TicketType `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ttResp)

	// Join before sold out -> 409 tier_not_sold_out
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types/"+ttResp.Data.ID.String()+"/waitlist", nil)
	req.Header.Set("Authorization", "Bearer "+userBToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "tier_not_sold_out") {
		t.Fatalf("expected 409 tier_not_sold_out, got %d: %s", rec.Code, rec.Body.String())
	}

	// User A fills the spot
	buyBody := mustMarshal(t, map[string]any{
		"event_id":        eventID.String(),
		"ticket_type_id":  ttResp.Data.ID.String(),
		"attendee_name":   "User A",
		"attendee_email":  "usera@xhibia.test",
		"idempotency_key": "http-wl-buy-1",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/purchase", bytes.NewReader(buyBody))
	req.Header.Set("Authorization", "Bearer "+userAToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 purchase, got %d: %s", rec.Code, rec.Body.String())
	}

	// User B joins waitlist -> 201 position 1
	joinBody := mustMarshal(t, map[string]any{"attendee_name": "User B"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types/"+ttResp.Data.ID.String()+"/waitlist", bytes.NewReader(joinBody))
	req.Header.Set("Authorization", "Bearer "+userBToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"position":1`) {
		t.Fatalf("expected 201 waitlist position 1, got %d: %s", rec.Code, rec.Body.String())
	}

	// Duplicate join -> 409 already_on_waitlist
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types/"+ttResp.Data.ID.String()+"/waitlist", nil)
	req.Header.Set("Authorization", "Bearer "+userBToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already_on_waitlist") {
		t.Fatalf("expected 409 already_on_waitlist, got %d: %s", rec.Code, rec.Body.String())
	}

	// GET /tickets/waitlist/my -> 200 with 1 entry
	req = httptest.NewRequest(http.MethodGet, "/api/v1/tickets/waitlist/my", nil)
	req.Header.Set("Authorization", "Bearer "+userBToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Tiny Tier") {
		t.Fatalf("expected 200 my waitlist, got %d: %s", rec.Code, rec.Body.String())
	}

	// GET /tickets/events/{id}/waitlist -> 403 for visitor, 200 for organizer
	req = httptest.NewRequest(http.MethodGet, "/api/v1/tickets/events/"+eventID.String()+"/waitlist", nil)
	req.Header.Set("Authorization", "Bearer "+userBToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for visitor listing event waitlist, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/tickets/events/"+eventID.String()+"/waitlist", nil)
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "User B") {
		t.Fatalf("expected 200 organizer waitlist, got %d: %s", rec.Code, rec.Body.String())
	}

	// DELETE /tickets/types/{id}/waitlist -> 200 cancelled
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/tickets/types/"+ttResp.Data.ID.String()+"/waitlist", nil)
	req.Header.Set("Authorization", "Bearer "+userBToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"cancelled"`) {
		t.Fatalf("expected 200 leaving waitlist, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestEventSummaryAndAttendeeCSVExportEndpoints(t *testing.T) {
	priv, pubPEM := generateTestRSA(t)
	verifier := auth.NewVerifier("xhibia-auth", "", pubPEM, time.Hour, 2*time.Second)

	repo := &simpleRepo{
		ticketTypes:     make(map[uuid.UUID]domain.TicketType),
		eventCapacities: make(map[uuid.UUID]int),
		promoCodes:      make(map[uuid.UUID]domain.PromoCode),
		tickets:         make(map[uuid.UUID]domain.Ticket),
		byQR:            make(map[string]uuid.UUID),
	}
	svc := service.NewTicketingService(repo, mockPayments{}, noopPublisher{}, &simpleCheckin{
		locks: make(map[string]bool),
		done:  make(map[string]bool),
	}, "secret", nil)
	h := handler.NewHandler(svc, okPinger{}, okPinger{}, okPinger{}, nil)
	router := handler.NewRouter(h, verifier, metrics.New())

	eventID := uuid.New()
	otherEventID := uuid.New()
	orgToken := signTestJWT(t, priv, uuid.New(), domain.RoleOrganizer, &eventID)
	otherOrgToken := signTestJWT(t, priv, uuid.New(), domain.RoleOrganizer, &otherEventID)
	visitorToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)
	exhibitorToken := signTestJWT(t, priv, uuid.New(), domain.RoleExhibitor, &eventID)
	kioskToken := signTestJWT(t, priv, uuid.New(), domain.RoleKiosk, &eventID)

	// Create tier and purchase ticket with spreadsheet formula payloads in name & company.
	ttBody := mustMarshal(t, map[string]any{
		"event_id":    eventID.String(),
		"name":        "General",
		"price_minor": 0,
		"currency":    "TRY",
		"quota":       5,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(ttBody))
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var ttResp struct {
		Data domain.TicketType `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ttResp)

	buyBody := mustMarshal(t, map[string]any{
		"event_id":         eventID.String(),
		"ticket_type_id":   ttResp.Data.ID.String(),
		"attendee_name":    "=CMD|' /C calc'!A0",
		"attendee_email":   "csv@xhibia.test",
		"attendee_company": "+Evil Corp",
		"attendee_title":   "@Director",
		"idempotency_key":  "http-csv-1",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/purchase", bytes.NewReader(buyBody))
	req.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 purchase, got %d: %s", rec.Code, rec.Body.String())
	}

	// RBAC: visitor, exhibitor, kiosk, and wrong-event organizer must receive 403 on summary & export.
	for _, deniedTok := range []string{visitorToken, exhibitorToken, kioskToken, otherOrgToken} {
		for _, path := range []string{
			"/api/v1/tickets/events/" + eventID.String() + "/summary",
			"/api/v1/tickets/events/" + eventID.String() + "/attendees/export",
		} {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.Header.Set("Authorization", "Bearer "+deniedTok)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != http.StatusForbidden {
				t.Fatalf("expected 403 on %s, got %d", path, w.Code)
			}
		}
	}

	// Summary 200 for scoped organizer
	req = httptest.NewRequest(http.MethodGet, "/api/v1/tickets/events/"+eventID.String()+"/summary", nil)
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total_active_tickets":1`) {
		t.Fatalf("expected 200 summary with 1 active ticket, got %d: %s", rec.Code, rec.Body.String())
	}

	// CSV Export 200 with UTF-8 BOM + formula injection sanitization
	req = httptest.NewRequest(http.MethodGet, "/api/v1/tickets/events/"+eventID.String()+"/attendees/export?status=issued", nil)
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 CSV export, got %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Fatalf("expected text/csv content type, got %q", ct)
	}
	rawBytes := rec.Body.Bytes()
	if len(rawBytes) < 3 || rawBytes[0] != 0xEF || rawBytes[1] != 0xBB || rawBytes[2] != 0xBF {
		t.Fatalf("expected UTF-8 BOM prefix on CSV export")
	}
	csvBody := string(rawBytes[3:])
	if !strings.HasPrefix(csvBody, "ticket_id,attendee_name,attendee_email,attendee_company,attendee_title,ticket_type,badge_label,section,status,payment_channel,discount_minor,final_price_minor,currency,checked_in_at,created_at\n") {
		t.Fatalf("unexpected CSV header: %s", csvBody)
	}
	if !strings.Contains(csvBody, "'=CMD") || !strings.Contains(csvBody, "'+Evil Corp") || !strings.Contains(csvBody, "'@Director") {
		t.Fatalf("expected formula-injection cells sanitized with leading apostrophe, got: %s", csvBody)
	}
	if got := handler.SanitizeCSVCell(" -100"); got != "' -100" {
		t.Fatalf("expected trimmed leading minus sanitized, got %q", got)
	}
}

func TestWebhookEndpointsRBACAndMaskedSecret(t *testing.T) {
	priv, pubPEM := generateTestRSA(t)
	verifier := auth.NewVerifier("xhibia-auth", "", pubPEM, time.Hour, 2*time.Second)

	// Local receiver server to verify POST /test HMAC delivery end-to-end.
	var receivedSig string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedSig = r.Header.Get("X-Xhibia-Signature")
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()

	repo := &simpleRepo{
		ticketTypes:     make(map[uuid.UUID]domain.TicketType),
		eventCapacities: make(map[uuid.UUID]int),
		promoCodes:      make(map[uuid.UUID]domain.PromoCode),
		tickets:         make(map[uuid.UUID]domain.Ticket),
		webhooks:        make(map[uuid.UUID]domain.WebhookEndpoint),
		byQR:            make(map[string]uuid.UUID),
	}
	svc := service.NewTicketingService(repo, mockPayments{}, noopPublisher{}, &simpleCheckin{
		locks: make(map[string]bool),
		done:  make(map[string]bool),
	}, "secret", nil).WithWebhookDispatcher(webhook.NewDispatcher(true, 2*time.Second))
	h := handler.NewHandler(svc, okPinger{}, okPinger{}, okPinger{}, nil)
	router := handler.NewRouter(h, verifier, metrics.New())

	eventID := uuid.New()
	orgToken := signTestJWT(t, priv, uuid.New(), domain.RoleOrganizer, &eventID)
	visitorToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)

	// Visitor denied (403).
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tickets/events/"+eventID.String()+"/webhooks", nil)
	req.Header.Set("Authorization", "Bearer "+visitorToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for visitor listing webhooks, got %d", rec.Code)
	}

	// Organizer creates webhook -> 201 with full secret ONCE.
	createBody := mustMarshal(t, map[string]any{
		"url":               receiver.URL,
		"description":       "Test Hook",
		"subscribed_events": []string{"ticket.issued", "ticket.cancelled"},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/events/"+eventID.String()+"/webhooks", bytes.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating webhook, got %d: %s", rec.Code, rec.Body.String())
	}
	var createdResp struct {
		Data domain.WebhookEndpointCreated `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createdResp)
	if createdResp.Data.Secret == "" || !strings.HasPrefix(createdResp.Data.Secret, "whsec_") {
		t.Fatalf("expected full whsec_ secret on create, got %+v", createdResp.Data)
	}

	// GET list must NOT leak full secret, only secret_masked.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/tickets/events/"+eventID.String()+"/webhooks", nil)
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), createdResp.Data.Secret) || !strings.Contains(rec.Body.String(), `"secret_masked"`) {
		t.Fatalf("expected masked secret in list without full secret leak: %s", rec.Body.String())
	}

	// POST /test delivers signed ping & records delivery.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tickets/webhooks/"+createdResp.Data.ID.String()+"/test", nil)
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"succeeded"`) || !strings.HasPrefix(receivedSig, "sha256=") {
		t.Fatalf("expected 200 succeeded test webhook with sha256 sig, got %d body=%s sig=%q", rec.Code, rec.Body.String(), receivedSig)
	}

	// GET /deliveries returns recorded delivery.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/tickets/webhooks/"+createdResp.Data.ID.String()+"/deliveries?limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"webhook.test"`) {
		t.Fatalf("expected 200 deliveries with webhook.test, got %d: %s", rec.Code, rec.Body.String())
	}

	// DELETE returns 204 No Content.
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/tickets/webhooks/"+createdResp.Data.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+orgToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting webhook, got %d", rec.Code)
	}
}

func TestHTTPCheckinSnapshotAndSyncEndpoints(t *testing.T) {
	priv, pubPEM := generateTestRSA(t)
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"algorithm":  "RS256",
			"issuer":     "xhibia-auth",
			"public_key": pubPEM,
		})
	}))
	defer authServer.Close()

	verifier := auth.NewVerifier("xhibia-auth", authServer.URL, "", time.Hour, 2*time.Second)
	repo := &simpleRepo{
		ticketTypes:     make(map[uuid.UUID]domain.TicketType),
		eventCapacities: make(map[uuid.UUID]int),
		tickets:         make(map[uuid.UUID]domain.Ticket),
		byQR:            make(map[string]uuid.UUID),
	}
	checkin := &simpleCheckin{locks: make(map[string]bool), done: make(map[string]bool)}
	promMetrics := metrics.New()
	svc := service.NewTicketingService(repo, mockPayments{}, noopPublisher{}, checkin, "qr-secret", nil).WithMetrics(promMetrics)
	h := handler.NewHandler(svc, okPinger{}, okPinger{}, okPinger{}, nil)
	router := handler.NewRouter(h, verifier, promMetrics)

	eventID := uuid.New()
	otherEventID := uuid.New()
	orgToken := signTestJWT(t, priv, uuid.New(), domain.RoleOrganizer, &eventID)
	kioskToken := signTestJWT(t, priv, uuid.New(), domain.RoleKiosk, &eventID)
	otherKioskToken := signTestJWT(t, priv, uuid.New(), domain.RoleKiosk, &otherEventID)
	visitorToken := signTestJWT(t, priv, uuid.New(), domain.RoleVisitor, nil)

	// Create free tier & purchase 1 ticket.
	createTierReq := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/types", bytes.NewReader(mustMarshal(t, map[string]any{
		"event_id":    eventID.String(),
		"name":        "Expo Entry",
		"price_minor": 0,
		"currency":    "TRY",
		"quota":       10,
	})))
	createTierReq.Header.Set("Authorization", "Bearer "+orgToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, createTierReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create tier: %d %s", rec.Code, rec.Body.String())
	}
	var tierResp struct {
		Data domain.TicketType `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tierResp)

	buyReq := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/purchase", bytes.NewReader(mustMarshal(t, map[string]any{
		"event_id":        eventID.String(),
		"ticket_type_id":  tierResp.Data.ID.String(),
		"attendee_name":   "Offline Guest",
		"attendee_email":  "offline@xhibia.test",
		"idempotency_key": "http-sync-1",
	})))
	buyReq.Header.Set("Authorization", "Bearer "+visitorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, buyReq)
	if rec.Code != http.StatusCreated {
		t.Fatalf("purchase ticket: %d %s", rec.Code, rec.Body.String())
	}
	var ticketResp struct {
		Data domain.Ticket `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ticketResp)

	// RBAC: visitor & wrong-event kiosk get 403 on snapshot.
	for _, tok := range []string{visitorToken, otherKioskToken} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/checkin/events/"+eventID.String()+"/snapshot", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 on snapshot, got %d", rec.Code)
		}
	}

	// Event-scoped kiosk fetches snapshot -> 200 with data, synced_at, total.
	snapReq := httptest.NewRequest(http.MethodGet, "/api/v1/checkin/events/"+eventID.String()+"/snapshot", nil)
	snapReq.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, snapReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 snapshot, got %d: %s", rec.Code, rec.Body.String())
	}
	var snapEnvelope struct {
		Data     []domain.CheckinSnapshotPass `json:"data"`
		SyncedAt time.Time                    `json:"synced_at"`
		Total    int                          `json:"total"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &snapEnvelope)
	if snapEnvelope.Total != 1 || len(snapEnvelope.Data) != 1 || snapEnvelope.SyncedAt.IsZero() {
		t.Fatalf("unexpected snapshot envelope: %+v", snapEnvelope)
	}

	// POST /sync checks in the pass and idempotently reports already_checked_in on replay.
	syncPayload := mustMarshal(t, map[string]any{
		"device_id": "gate-a-ipad",
		"records": []map[string]string{
			{
				"qr_token":      *ticketResp.Data.QRToken,
				"checked_in_at": time.Now().UTC().Add(-5 * time.Minute).Format(time.RFC3339),
			},
			{
				"qr_token":      "invalid-qr-token",
				"checked_in_at": time.Now().UTC().Format(time.RFC3339),
			},
		},
	})
	syncReq := httptest.NewRequest(http.MethodPost, "/api/v1/checkin/events/"+eventID.String()+"/sync", bytes.NewReader(syncPayload))
	syncReq.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, syncReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 sync, got %d: %s", rec.Code, rec.Body.String())
	}
	var syncResp struct {
		Data domain.CheckinSyncResponse `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &syncResp)
	if syncResp.Data.Synced != 1 || syncResp.Data.Rejected != 1 || syncResp.Data.AlreadyCheckedIn != 0 {
		t.Fatalf("unexpected sync response: %+v", syncResp.Data)
	}

	// Replay same batch -> already_checked_in=1.
	replayReq := httptest.NewRequest(http.MethodPost, "/api/v1/checkin/events/"+eventID.String()+"/sync", bytes.NewReader(syncPayload))
	replayReq.Header.Set("Authorization", "Bearer "+kioskToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, replayReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 replay sync, got %d: %s", rec.Code, rec.Body.String())
	}
	var replayResp struct {
		Data domain.CheckinSyncResponse `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &replayResp)
	if replayResp.Data.Synced != 0 || replayResp.Data.AlreadyCheckedIn != 1 || replayResp.Data.Rejected != 1 {
		t.Fatalf("unexpected replay response: %+v", replayResp.Data)
	}
}
