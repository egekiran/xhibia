package service_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/auth"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/grpcclient"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/pb/paymentv1"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/repository"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/service"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/webhook"
	"github.com/google/uuid"
)

type memoryTicketStore struct {
	mu              sync.Mutex
	ticketTypes     map[uuid.UUID]domain.TicketType
	eventCapacities map[uuid.UUID]int
	promoCodes      map[uuid.UUID]domain.PromoCode
	tickets           map[uuid.UUID]domain.Ticket
	waitlist          []domain.WaitlistEntry
	webhooks          map[uuid.UUID]domain.WebhookEndpoint
	webhookDeliveries []domain.WebhookDelivery
	byIdem            map[string]uuid.UUID
	byQR            map[string]uuid.UUID
}

func newMemoryTicketStore() *memoryTicketStore {
	return &memoryTicketStore{
		ticketTypes:     make(map[uuid.UUID]domain.TicketType),
		eventCapacities: make(map[uuid.UUID]int),
		promoCodes:      make(map[uuid.UUID]domain.PromoCode),
		tickets:         make(map[uuid.UUID]domain.Ticket),
		webhooks:        make(map[uuid.UUID]domain.WebhookEndpoint),
		byIdem:          make(map[string]uuid.UUID),
		byQR:            make(map[string]uuid.UUID),
	}
}

func (m *memoryTicketStore) CreateTicketType(_ context.Context, tt domain.TicketType) (domain.TicketType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if tt.ID == uuid.Nil {
		tt.ID = uuid.New()
	}
	now := time.Now().UTC()
	tt.CreatedAt = now
	tt.UpdatedAt = now
	tt.Remaining = tt.Quota - tt.SoldCount
	m.ticketTypes[tt.ID] = tt
	return tt, nil
}

func (m *memoryTicketStore) ListActiveTicketTypes(_ context.Context, eventID uuid.UUID) ([]domain.TicketType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.TicketType, 0)
	for _, tt := range m.ticketTypes {
		if tt.EventID == eventID && tt.IsActive {
			tt.Remaining = tt.Quota - tt.SoldCount
			out = append(out, tt)
		}
	}
	return out, nil
}

func (m *memoryTicketStore) GetTicketTypeByID(_ context.Context, eventID, ticketTypeID uuid.UUID) (domain.TicketType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tt, ok := m.ticketTypes[ticketTypeID]
	if !ok || tt.EventID != eventID {
		return domain.TicketType{}, domain.ErrNotFound
	}
	tt.Remaining = tt.Quota - tt.SoldCount
	return tt, nil
}

func (m *memoryTicketStore) CreatePromoCode(_ context.Context, promo domain.PromoCode) (domain.PromoCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.promoCodes {
		if existing.EventID == promo.EventID && existing.Code == promo.Code {
			return domain.PromoCode{}, domain.ErrDuplicatePromoCode
		}
	}
	if promo.ID == uuid.Nil {
		promo.ID = uuid.New()
	}
	promo.CreatedAt = time.Now().UTC()
	m.promoCodes[promo.ID] = promo
	return promo, nil
}

func (m *memoryTicketStore) ListPromoCodes(_ context.Context, eventID uuid.UUID) ([]domain.PromoCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.PromoCode, 0)
	for _, p := range m.promoCodes {
		if p.EventID == eventID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memoryTicketStore) GetPromoCodeByID(_ context.Context, promoCodeID uuid.UUID) (domain.PromoCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.promoCodes[promoCodeID]
	if !ok {
		return domain.PromoCode{}, domain.ErrPromoNotFound
	}
	return p, nil
}

func (m *memoryTicketStore) GetPromoCodeByEventAndCode(_ context.Context, eventID uuid.UUID, code string) (domain.PromoCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.promoCodes {
		if p.EventID == eventID && p.Code == code {
			return p, nil
		}
	}
	return domain.PromoCode{}, domain.ErrPromoNotFound
}

func (m *memoryTicketStore) UpdatePromoCode(_ context.Context, params repository.UpdatePromoCodeParams) (domain.PromoCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.promoCodes[params.ID]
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
	m.promoCodes[p.ID] = p
	return p, nil
}

func (m *memoryTicketStore) SetEventCapacity(_ context.Context, eventID uuid.UUID, maxCapacity *int) (domain.EventCapacity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if maxCapacity == nil {
		delete(m.eventCapacities, eventID)
	} else {
		m.eventCapacities[eventID] = *maxCapacity
	}
	return m.buildEventCapacityLocked(eventID), nil
}

func (m *memoryTicketStore) GetEventCapacity(_ context.Context, eventID uuid.UUID) (domain.EventCapacity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buildEventCapacityLocked(eventID), nil
}

func (m *memoryTicketStore) buildEventCapacityLocked(eventID uuid.UUID) domain.EventCapacity {
	totalSold := 0
	for _, tt := range m.ticketTypes {
		if tt.EventID == eventID {
			totalSold += tt.SoldCount
		}
	}
	capVal, ok := m.eventCapacities[eventID]
	if !ok {
		return domain.EventCapacity{EventID: eventID, TotalSold: totalSold}
	}
	rem := max(0, capVal-totalSold)
	return domain.EventCapacity{
		EventID:     eventID,
		MaxCapacity: &capVal,
		TotalSold:   totalSold,
		Remaining:   &rem,
	}
}

func (m *memoryTicketStore) ReserveAndCreateTicket(_ context.Context, params repository.ReserveTicketParams) (repository.ReserveTicketResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if id, ok := m.byIdem[params.IdempotencyKey]; ok {
		existing := m.tickets[id]
		if existing.UserID != params.UserID {
			return repository.ReserveTicketResult{}, domain.ErrIdempotencyConflict
		}
		return repository.ReserveTicketResult{Ticket: existing, AlreadyExists: true}, nil
	}

	tt, ok := m.ticketTypes[params.TicketTypeID]
	if !ok || tt.EventID != params.EventID {
		return repository.ReserveTicketResult{}, domain.ErrNotFound
	}
	if !tt.IsActive {
		return repository.ReserveTicketResult{}, domain.ErrTicketInactive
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
		for _, existing := range m.tickets {
			if existing.TicketTypeID == tt.ID && existing.UserID == params.UserID && existing.Status != domain.TicketStatusCancelled {
				owned++
			}
		}
		if owned >= *tt.MaxPerUser {
			return repository.ReserveTicketResult{}, domain.ErrPerUserLimitReached
		}
	}
	if maxCap, hasCap := m.eventCapacities[params.EventID]; hasCap {
		totalSold := 0
		for _, other := range m.ticketTypes {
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
		for _, p := range m.promoCodes {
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
		m.promoCodes[found.ID] = *found
		idCopy := found.ID
		promoCodeID = &idCopy
	}

	tt.SoldCount++
	tt.Remaining = tt.Quota - tt.SoldCount
	m.ticketTypes[tt.ID] = tt

	ticketID := uuid.New()
	status := domain.TicketStatusPendingPayment
	paymentChannel := domain.PaymentChannelOnline
	var qrToken *string
	if finalPriceMinor == 0 {
		tok, err := params.GenerateQR(ticketID, params.EventID)
		if err != nil {
			return repository.ReserveTicketResult{}, err
		}
		status = domain.TicketStatusIssued
		paymentChannel = domain.PaymentChannelFree
		qrToken = &tok
		m.byQR[tok] = ticketID
	}

	perks := make([]string, len(tt.Perks))
	copy(perks, tt.Perks)
	finalPriceCopy := finalPriceMinor
	ticket := domain.Ticket{
		ID:              ticketID,
		EventID:         params.EventID,
		TicketTypeID:    tt.ID,
		TicketTypeName:  tt.Name,
		TicketTypePrice: tt.PriceMinor,
		Currency:        tt.Currency,
		Section:         tt.Section,
		Perks:           perks,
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
		FinalPriceMinor: &finalPriceCopy,
		Status:          status,
		QRToken:         qrToken,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	m.tickets[ticket.ID] = ticket
	m.byIdem[params.IdempotencyKey] = ticket.ID

	return repository.ReserveTicketResult{
		Ticket:          ticket,
		TicketType:      tt,
		FinalPriceMinor: finalPriceMinor,
	}, nil
}

func (m *memoryTicketStore) SetPaymentID(_ context.Context, ticketID, paymentID uuid.UUID) (domain.Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tickets[ticketID]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	t.PaymentID = &paymentID
	m.tickets[ticketID] = t
	return t, nil
}

func (m *memoryTicketStore) GetTicketByID(_ context.Context, ticketID uuid.UUID) (domain.Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tickets[ticketID]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	return t, nil
}

func (m *memoryTicketStore) ListUserTickets(_ context.Context, userID uuid.UUID) ([]domain.Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Ticket, 0)
	for _, t := range m.tickets {
		if t.UserID == userID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *memoryTicketStore) MarkTicketIssued(_ context.Context, ticketID uuid.UUID, generateQR func(ticketID, eventID uuid.UUID) (string, error)) (domain.Ticket, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tickets[ticketID]
	if !ok {
		return domain.Ticket{}, false, domain.ErrNotFound
	}
	if t.Status == domain.TicketStatusIssued {
		return t, false, nil
	}
	if t.Status != domain.TicketStatusPendingPayment {
		return domain.Ticket{}, false, domain.ErrInvalidState
	}
	tok, err := generateQR(t.ID, t.EventID)
	if err != nil {
		return domain.Ticket{}, false, err
	}
	t.Status = domain.TicketStatusIssued
	t.QRToken = &tok
	m.tickets[ticketID] = t
	m.byQR[tok] = ticketID
	return t, true, nil
}

func (m *memoryTicketStore) CancelTicketAndReleaseQuota(_ context.Context, ticketID uuid.UUID) (domain.Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tickets[ticketID]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	if t.Status == domain.TicketStatusCancelled {
		return t, nil
	}
	if t.Status != domain.TicketStatusPendingPayment {
		return domain.Ticket{}, domain.ErrInvalidState
	}
	tt := m.ticketTypes[t.TicketTypeID]
	if tt.SoldCount > 0 {
		tt.SoldCount--
		tt.Remaining = tt.Quota - tt.SoldCount
		m.ticketTypes[tt.ID] = tt
	}
	if t.PromoCodeID != nil {
		if p, exists := m.promoCodes[*t.PromoCodeID]; exists && p.UsedCount > 0 {
			p.UsedCount--
			m.promoCodes[p.ID] = p
		}
	}
	t.Status = domain.TicketStatusCancelled
	m.tickets[ticketID] = t
	return t, nil
}

func (m *memoryTicketStore) CancelIssuedTicket(_ context.Context, params repository.CancelIssuedTicketParams) (domain.Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tickets[params.TicketID]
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
	tt := m.ticketTypes[t.TicketTypeID]
	if tt.SoldCount > 0 {
		tt.SoldCount--
		tt.Remaining = tt.Quota - tt.SoldCount
		m.ticketTypes[tt.ID] = tt
	}
	if t.PromoCodeID != nil {
		if p, exists := m.promoCodes[*t.PromoCodeID]; exists && p.UsedCount > 0 {
			p.UsedCount--
			m.promoCodes[p.ID] = p
		}
	}
	now := time.Now().UTC()
	by := params.CancelledByUserID
	t.Status = domain.TicketStatusCancelled
	t.CancelledAt = &now
	t.CancelledByUserID = &by
	t.CancellationReason = params.Reason
	t.RefundID = params.RefundID
	t.UpdatedAt = now
	m.tickets[t.ID] = t
	return t, nil
}

func (m *memoryTicketStore) CheckInByQRToken(ctx context.Context, qrToken string, eventID uuid.UUID) (domain.CheckinBadge, error) {
	return m.CheckInByQRTokenAt(ctx, qrToken, eventID, nil)
}

func (m *memoryTicketStore) CheckInByQRTokenAt(_ context.Context, qrToken string, eventID uuid.UUID, checkedInAt *time.Time) (domain.CheckinBadge, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byQR[qrToken]
	if !ok {
		return domain.CheckinBadge{}, domain.ErrNotFound
	}
	t := m.tickets[id]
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
	m.tickets[id] = t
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

func (m *memoryTicketStore) ListCheckinSnapshot(_ context.Context, eventID uuid.UUID) ([]domain.CheckinSnapshotPass, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.CheckinSnapshotPass, 0)
	for _, t := range m.tickets {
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

func (m *memoryTicketStore) ListDeskAttendees(_ context.Context, params repository.ListDeskAttendeesParams) ([]domain.DeskAttendee, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(params.Query))
	out := make([]domain.DeskAttendee, 0)
	for _, t := range m.tickets {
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
		if params.Limit > 0 && len(out) >= params.Limit {
			break
		}
	}
	return out, nil
}

func (m *memoryTicketStore) UpdateDeskAttendee(_ context.Context, params repository.UpdateDeskAttendeeParams) (domain.Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tickets[params.TicketID]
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
	m.tickets[t.ID] = t
	return t, nil
}

func (m *memoryTicketStore) GetOrPrintDeskBadge(_ context.Context, ticketID uuid.UUID, markCheckedIn bool) (domain.DeskBadge, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tickets[ticketID]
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
		m.tickets[t.ID] = t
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

func (m *memoryTicketStore) CreateWalkInTicket(_ context.Context, params repository.CreateWalkInTicketParams) (repository.CreateWalkInTicketResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if id, ok := m.byIdem[params.IdempotencyKey]; ok {
		existing := m.tickets[id]
		if existing.EventID != params.EventID {
			return repository.CreateWalkInTicketResult{}, domain.ErrIdempotencyConflict
		}
		return repository.CreateWalkInTicketResult{
			Ticket:        existing,
			Badge:         memTicketToDeskBadge(existing),
			AlreadyExists: true,
		}, nil
	}

	tt, ok := m.ticketTypes[params.TicketTypeID]
	if !ok || tt.EventID != params.EventID {
		return repository.CreateWalkInTicketResult{}, domain.ErrNotFound
	}
	if !tt.IsActive {
		return repository.CreateWalkInTicketResult{}, domain.ErrTicketInactive
	}
	if tt.PriceMinor == 0 && params.PaymentMethod != domain.PaymentChannelFree {
		return repository.CreateWalkInTicketResult{}, domain.ErrInvalidInput
	}
	if tt.PriceMinor > 0 && params.PaymentMethod != domain.PaymentChannelCash && params.PaymentMethod != domain.PaymentChannelPOS {
		return repository.CreateWalkInTicketResult{}, domain.ErrInvalidInput
	}
	if maxCap, hasCap := m.eventCapacities[params.EventID]; hasCap {
		totalSold := 0
		for _, other := range m.ticketTypes {
			if other.EventID == params.EventID {
				totalSold += other.SoldCount
			}
		}
		if totalSold >= maxCap {
			return repository.CreateWalkInTicketResult{}, domain.ErrEventCapacityReached
		}
	}
	if tt.SoldCount >= tt.Quota {
		return repository.CreateWalkInTicketResult{}, domain.ErrSoldOut
	}

	tt.SoldCount++
	tt.Remaining = tt.Quota - tt.SoldCount
	m.ticketTypes[tt.ID] = tt

	now := time.Now().UTC()
	ticketID := uuid.New()
	qrToken, err := params.GenerateQR(ticketID, params.EventID)
	if err != nil {
		return repository.CreateWalkInTicketResult{}, err
	}
	status := domain.TicketStatusIssued
	var checkedInAt *time.Time
	if params.MarkCheckedIn {
		status = domain.TicketStatusCheckedIn
		checkedInAt = &now
	}
	perks := make([]string, len(tt.Perks))
	copy(perks, tt.Perks)
	opID := params.OperatorUserID
	ticket := domain.Ticket{
		ID:              ticketID,
		EventID:         params.EventID,
		TicketTypeID:    tt.ID,
		TicketTypeName:  tt.Name,
		TicketTypePrice: tt.PriceMinor,
		Currency:        tt.Currency,
		Section:         tt.Section,
		Perks:           perks,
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
		QRToken:         &qrToken,
		CheckedInAt:     checkedInAt,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	m.tickets[ticketID] = ticket
	m.byIdem[params.IdempotencyKey] = ticketID
	m.byQR[qrToken] = ticketID

	return repository.CreateWalkInTicketResult{
		Ticket:        ticket,
		TicketType:    tt,
		Badge:         memTicketToDeskBadge(ticket),
		AlreadyExists: false,
	}, nil
}

func (m *memoryTicketStore) IssueExhibitorPass(_ context.Context, params repository.IssueExhibitorPassParams) (repository.IssueExhibitorPassResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if id, ok := m.byIdem[params.IdempotencyKey]; ok {
		existing := m.tickets[id]
		if existing.EventID != params.EventID {
			return repository.IssueExhibitorPassResult{}, domain.ErrIdempotencyConflict
		}
		return repository.IssueExhibitorPassResult{
			Ticket:        existing,
			AlreadyExists: true,
		}, nil
	}

	var matchedTT domain.TicketType
	found := false
	for _, tt := range m.ticketTypes {
		if tt.EventID == params.EventID && tt.Name == params.TicketTypeName {
			matchedTT = tt
			found = true
			break
		}
	}
	now := time.Now().UTC()
	if !found {
		label := params.BadgeLabel
		matchedTT = domain.TicketType{
			ID:         uuid.New(),
			EventID:    params.EventID,
			Name:       params.TicketTypeName,
			PriceMinor: 0,
			Currency:   "TRY",
			Quota:      100000,
			SoldCount:  0,
			IsActive:   false,
			Perks:      []string{},
			BadgeLabel: &label,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
	}
	matchedTT.SoldCount++
	matchedTT.Remaining = max(0, matchedTT.Quota-matchedTT.SoldCount)
	m.ticketTypes[matchedTT.ID] = matchedTT

	ticketID := uuid.New()
	qrToken, err := params.GenerateQR(ticketID, params.EventID)
	if err != nil {
		return repository.IssueExhibitorPassResult{}, err
	}
	exID := params.ExhibitorID
	ticket := domain.Ticket{
		ID:              ticketID,
		EventID:         params.EventID,
		TicketTypeID:    matchedTT.ID,
		TicketTypeName:  matchedTT.Name,
		Section:         matchedTT.Section,
		Perks:           []string{},
		BadgeLabel:      matchedTT.BadgeLabel,
		UserID:          params.ExhibitorID,
		IdempotencyKey:  params.IdempotencyKey,
		AttendeeName:    params.AttendeeName,
		AttendeeEmail:   params.AttendeeEmail,
		AttendeeCompany: params.AttendeeCompany,
		AttendeeTitle:   params.AttendeeTitle,
		PaymentChannel:  domain.PaymentChannelFree,
		IssuedByUserID:  &exID,
		Status:          domain.TicketStatusIssued,
		QRToken:         &qrToken,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	m.tickets[ticketID] = ticket
	m.byIdem[params.IdempotencyKey] = ticketID
	m.byQR[qrToken] = ticketID

	return repository.IssueExhibitorPassResult{
		Ticket:        ticket,
		AlreadyExists: false,
	}, nil
}

func (m *memoryTicketStore) JoinWaitlist(_ context.Context, params repository.JoinWaitlistParams) (domain.WaitlistEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tt, ok := m.ticketTypes[params.TicketTypeID]
	if !ok {
		return domain.WaitlistEntry{}, domain.ErrNotFound
	}
	if !tt.IsActive {
		return domain.WaitlistEntry{}, domain.ErrTicketInactive
	}
	if tt.SoldCount < tt.Quota {
		return domain.WaitlistEntry{}, domain.ErrTierNotSoldOut
	}
	waitingCount := 0
	for _, w := range m.waitlist {
		if w.TicketTypeID == params.TicketTypeID && w.Status == domain.WaitlistStatusWaiting {
			if w.UserID == params.UserID {
				return domain.WaitlistEntry{}, domain.ErrAlreadyOnWaitlist
			}
			waitingCount++
		}
	}
	pos := waitingCount + 1
	entry := domain.WaitlistEntry{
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
	m.waitlist = append(m.waitlist, entry)
	return entry, nil
}

func (m *memoryTicketStore) LeaveWaitlist(_ context.Context, ticketTypeID, userID uuid.UUID) (domain.WaitlistEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.waitlist {
		if m.waitlist[i].TicketTypeID == ticketTypeID && m.waitlist[i].UserID == userID && m.waitlist[i].Status == domain.WaitlistStatusWaiting {
			m.waitlist[i].Status = domain.WaitlistStatusCancelled
			m.waitlist[i].Position = nil
			return m.waitlist[i], nil
		}
	}
	return domain.WaitlistEntry{}, domain.ErrNotFound
}

func (m *memoryTicketStore) ListMyWaitlist(_ context.Context, userID uuid.UUID) ([]domain.WaitlistEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	positions := make(map[uuid.UUID]int)
	counts := make(map[uuid.UUID]int)
	for _, w := range m.waitlist {
		if w.Status == domain.WaitlistStatusWaiting {
			counts[w.TicketTypeID]++
			positions[w.ID] = counts[w.TicketTypeID]
		}
	}
	out := make([]domain.WaitlistEntry, 0)
	for _, w := range m.waitlist {
		if w.UserID == userID && (w.Status == domain.WaitlistStatusWaiting || w.Status == domain.WaitlistStatusNotified) {
			cp := w
			if pos, ok := positions[w.ID]; ok {
				p := pos
				cp.Position = &p
			} else {
				cp.Position = nil
			}
			out = append(out, cp)
		}
	}
	return out, nil
}

func (m *memoryTicketStore) ListEventWaitlist(_ context.Context, eventID uuid.UUID) ([]domain.WaitlistEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	positions := make(map[uuid.UUID]int)
	counts := make(map[uuid.UUID]int)
	for _, w := range m.waitlist {
		if w.EventID == eventID && w.Status == domain.WaitlistStatusWaiting {
			counts[w.TicketTypeID]++
			positions[w.ID] = counts[w.TicketTypeID]
		}
	}
	out := make([]domain.WaitlistEntry, 0)
	for _, w := range m.waitlist {
		if w.EventID == eventID {
			cp := w
			if pos, ok := positions[w.ID]; ok {
				p := pos
				cp.Position = &p
			} else {
				cp.Position = nil
			}
			out = append(out, cp)
		}
	}
	return out, nil
}

func (m *memoryTicketStore) ClaimNextWaitlistEntry(_ context.Context, ticketTypeID uuid.UUID) (*domain.WaitlistEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.waitlist {
		if m.waitlist[i].TicketTypeID == ticketTypeID && m.waitlist[i].Status == domain.WaitlistStatusWaiting {
			now := time.Now().UTC()
			m.waitlist[i].Status = domain.WaitlistStatusNotified
			m.waitlist[i].NotifiedAt = &now
			m.waitlist[i].Position = nil
			cp := m.waitlist[i]
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memoryTicketStore) GetEventSummary(_ context.Context, eventID uuid.UUID) (domain.EventSummaryReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	report := domain.EventSummaryReport{
		EventID:  eventID,
		Currency: "TRY",
		Tiers:    make([]domain.TierSummaryItem, 0),
	}
	tierItems := make(map[uuid.UUID]*domain.TierSummaryItem)
	for _, tt := range m.ticketTypes {
		if tt.EventID != eventID {
			continue
		}
		if report.Currency == "TRY" && tt.Currency != "" {
			report.Currency = tt.Currency
		}
		item := &domain.TierSummaryItem{
			TicketTypeID: tt.ID,
			Name:         tt.Name,
			BadgeLabel:   tt.BadgeLabel,
			Section:      tt.Section,
			Quota:        tt.Quota,
			SoldCount:    tt.SoldCount,
			Currency:     tt.Currency,
		}
		tierItems[tt.ID] = item
	}
	chMap := map[domain.PaymentChannel]*domain.PaymentChannelSummaryItem{
		domain.PaymentChannelOnline: {Channel: domain.PaymentChannelOnline},
		domain.PaymentChannelCash:   {Channel: domain.PaymentChannelCash},
		domain.PaymentChannelPOS:    {Channel: domain.PaymentChannelPOS},
		domain.PaymentChannelFree:   {Channel: domain.PaymentChannelFree},
	}
	for _, t := range m.tickets {
		if t.EventID != eventID {
			continue
		}
		ti := tierItems[t.TicketTypeID]
		netMinor := t.TicketTypePrice - t.DiscountMinor
		if t.FinalPriceMinor != nil {
			netMinor = *t.FinalPriceMinor
		} else if t.PaymentChannel == domain.PaymentChannelFree {
			netMinor = 0
		}
		switch t.Status {
		case domain.TicketStatusIssued, domain.TicketStatusCheckedIn:
			report.TotalActiveTickets++
			report.TotalDiscountMinor += t.DiscountMinor
			report.NetRevenueMinor += netMinor
			if t.Status == domain.TicketStatusCheckedIn {
				report.TotalCheckedIn++
				if ti != nil {
					ti.CheckedInCount++
				}
			}
			if ti != nil {
				ti.NetRevenueMinor += netMinor
			}
			if chItem, ok := chMap[t.PaymentChannel]; ok {
				chItem.Count++
				chItem.NetRevenueMinor += netMinor
			}
		case domain.TicketStatusCancelled:
			report.TotalCancelled++
			if ti != nil {
				ti.CancelledCount++
			}
		}
	}
	report.GrossRevenueMinor = report.NetRevenueMinor + report.TotalDiscountMinor
	if report.TotalActiveTickets > 0 {
		report.CheckInRate = math.Round((float64(report.TotalCheckedIn)/float64(report.TotalActiveTickets))*10000) / 100
	}
	for _, w := range m.waitlist {
		if w.EventID == eventID && w.Status == domain.WaitlistStatusWaiting {
			report.WaitlistWaitingCount++
		}
	}
	for _, item := range tierItems {
		report.Tiers = append(report.Tiers, *item)
	}
	report.PaymentChannels = []domain.PaymentChannelSummaryItem{
		*chMap[domain.PaymentChannelOnline],
		*chMap[domain.PaymentChannelCash],
		*chMap[domain.PaymentChannelPOS],
		*chMap[domain.PaymentChannelFree],
	}
	return report, nil
}

func (m *memoryTicketStore) ListEventAttendeesForExport(_ context.Context, params repository.ExportEventAttendeesParams) ([]domain.AttendeeExportRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(params.Query))
	out := make([]domain.AttendeeExportRow, 0)
	for _, t := range m.tickets {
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
		if q != "" {
			comp := ""
			if t.AttendeeCompany != nil {
				comp = *t.AttendeeCompany
			}
			if !strings.Contains(strings.ToLower(t.AttendeeName), q) &&
				!strings.Contains(strings.ToLower(t.AttendeeEmail), q) &&
				!strings.Contains(strings.ToLower(comp), q) {
				continue
			}
		}
		finalMinor := t.TicketTypePrice - t.DiscountMinor
		if t.FinalPriceMinor != nil {
			finalMinor = *t.FinalPriceMinor
		}
		currency := t.Currency
		if currency == "" {
			currency = "TRY"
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
			Currency:        currency,
			CheckedInAt:     t.CheckedInAt,
			CreatedAt:       t.CreatedAt,
		})
	}
	return out, nil
}

func (m *memoryTicketStore) CreateWebhookEndpoint(_ context.Context, ep domain.WebhookEndpoint) (domain.WebhookEndpoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ep.ID == uuid.Nil {
		ep.ID = uuid.New()
	}
	now := time.Now().UTC()
	ep.CreatedAt = now
	ep.UpdatedAt = now
	m.webhooks[ep.ID] = ep
	return ep, nil
}

func (m *memoryTicketStore) ListWebhookEndpoints(_ context.Context, eventID uuid.UUID) ([]domain.WebhookEndpoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.WebhookEndpoint, 0)
	for _, ep := range m.webhooks {
		if ep.EventID != eventID {
			continue
		}
		cp := ep
		for i := len(m.webhookDeliveries) - 1; i >= 0; i-- {
			if m.webhookDeliveries[i].WebhookEndpointID == ep.ID {
				st := m.webhookDeliveries[i].Status
				ts := m.webhookDeliveries[i].DeliveredAt
				cp.LastDeliveryStatus = &st
				cp.LastDeliveredAt = &ts
				break
			}
		}
		out = append(out, cp)
	}
	return out, nil
}

func (m *memoryTicketStore) GetWebhookEndpointByID(_ context.Context, webhookID uuid.UUID) (domain.WebhookEndpoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ep, ok := m.webhooks[webhookID]
	if !ok {
		return domain.WebhookEndpoint{}, domain.ErrNotFound
	}
	return ep, nil
}

func (m *memoryTicketStore) UpdateWebhookEndpoint(_ context.Context, params repository.UpdateWebhookEndpointParams) (domain.WebhookEndpoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ep, ok := m.webhooks[params.ID]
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
	ep.UpdatedAt = time.Now().UTC()
	m.webhooks[ep.ID] = ep
	return ep, nil
}

func (m *memoryTicketStore) DeleteWebhookEndpoint(_ context.Context, webhookID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.webhooks[webhookID]; !ok {
		return domain.ErrNotFound
	}
	delete(m.webhooks, webhookID)
	return nil
}

func (m *memoryTicketStore) ListActiveWebhooksForEventType(_ context.Context, eventID uuid.UUID, eventType string) ([]domain.WebhookEndpoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.WebhookEndpoint, 0)
	for _, ep := range m.webhooks {
		if ep.EventID != eventID || !ep.IsActive {
			continue
		}
		for _, sub := range ep.SubscribedEvents {
			if sub == eventType {
				out = append(out, ep)
				break
			}
		}
	}
	return out, nil
}

func (m *memoryTicketStore) RecordWebhookDelivery(_ context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	if d.DeliveredAt.IsZero() {
		d.DeliveredAt = time.Now().UTC()
	}
	m.webhookDeliveries = append(m.webhookDeliveries, d)
	return d, nil
}

func (m *memoryTicketStore) ListWebhookDeliveries(_ context.Context, webhookID uuid.UUID, limit int) ([]domain.WebhookDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.WebhookDelivery, 0)
	for i := len(m.webhookDeliveries) - 1; i >= 0; i-- {
		if m.webhookDeliveries[i].WebhookEndpointID == webhookID {
			out = append(out, m.webhookDeliveries[i])
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func memTicketToDeskBadge(t domain.Ticket) domain.DeskBadge {
	perks := t.Perks
	if perks == nil {
		perks = []string{}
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
		Perks:           perks,
		QRToken:         t.QRToken,
		CheckedInAt:     t.CheckedInAt,
		PaymentChannel:  t.PaymentChannel,
		Reprint:         false,
	}
}

type memoryCheckinStore struct {
	mu    sync.Mutex
	locks map[string]bool
	done  map[string]bool
}

func newMemoryCheckinStore() *memoryCheckinStore {
	return &memoryCheckinStore{
		locks: make(map[string]bool),
		done:  make(map[string]bool),
	}
}

func (s *memoryCheckinStore) IsCheckedIn(_ context.Context, qrToken string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done[qrToken], nil
}

func (s *memoryCheckinStore) AcquireScanLock(_ context.Context, qrToken string, _ time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks[qrToken] {
		return false, nil
	}
	s.locks[qrToken] = true
	return true, nil
}

func (s *memoryCheckinStore) ReleaseScanLock(_ context.Context, qrToken string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.locks, qrToken)
	return nil
}

func (s *memoryCheckinStore) MarkCheckedIn(_ context.Context, qrToken string, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done[qrToken] = true
	return nil
}

func (s *memoryCheckinStore) ClearCheckIn(_ context.Context, qrToken string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.done, qrToken)
	delete(s.locks, qrToken)
	return nil
}

type publishedMessage struct {
	routingKey string
	payload    any
}

type spyPublisher struct {
	mu       sync.Mutex
	messages []publishedMessage
}

func (p *spyPublisher) Publish(_ context.Context, routingKey string, payload any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.messages = append(p.messages, publishedMessage{routingKey: routingKey, payload: payload})
	return nil
}

func (p *spyPublisher) countByRoutingKey(key string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, msg := range p.messages {
		if msg.routingKey == key {
			n++
		}
	}
	return n
}

func (p *spyPublisher) lastByRoutingKey(key string) (any, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := len(p.messages) - 1; i >= 0; i-- {
		if p.messages[i].routingKey == key {
			return p.messages[i].payload, true
		}
	}
	return nil, false
}

type stubPaymentGateway struct {
	mu              sync.Mutex
	statuses        map[uuid.UUID]paymentv1.PaymentStatus
	amounts         map[uuid.UUID]int64
	currencies      map[uuid.UUID]string
	failCreate      bool
	failRefund      bool
	createCalls     int
	getCalls        int
	refundCalls     int
	lastAmount      int64
	lastRefundInput grpcclient.RefundPaymentInput
}

func newStubPaymentGateway() *stubPaymentGateway {
	return &stubPaymentGateway{
		statuses:   make(map[uuid.UUID]paymentv1.PaymentStatus),
		amounts:    make(map[uuid.UUID]int64),
		currencies: make(map[uuid.UUID]string),
	}
}

func (g *stubPaymentGateway) CreatePaymentIntent(_ context.Context, input grpcclient.PaymentIntentInput) (grpcclient.PaymentResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.createCalls++
	g.lastAmount = input.AmountMinor
	if g.failCreate {
		return grpcclient.PaymentResult{}, errors.New("rpc unavailable")
	}
	id := uuid.New()
	g.statuses[id] = paymentv1.PaymentStatus_PENDING
	g.amounts[id] = input.AmountMinor
	g.currencies[id] = input.Currency
	return grpcclient.PaymentResult{
		PaymentID: id,
		Status:    paymentv1.PaymentStatus_PENDING,
	}, nil
}

func (g *stubPaymentGateway) GetPaymentStatus(_ context.Context, paymentID uuid.UUID) (grpcclient.PaymentResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.getCalls++
	status, ok := g.statuses[paymentID]
	if !ok {
		return grpcclient.PaymentResult{}, errors.New("not found")
	}
	return grpcclient.PaymentResult{
		PaymentID: paymentID,
		Status:    status,
	}, nil
}

func (g *stubPaymentGateway) RefundPayment(_ context.Context, input grpcclient.RefundPaymentInput) (grpcclient.RefundPaymentResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refundCalls++
	g.lastRefundInput = input
	if g.failRefund {
		return grpcclient.RefundPaymentResult{}, errors.New("refund rpc failed")
	}
	g.statuses[input.TransactionID] = paymentv1.PaymentStatus_REFUNDED
	currency := g.currencies[input.TransactionID]
	if currency == "" {
		currency = "TRY"
	}
	return grpcclient.RefundPaymentResult{
		RefundID:            "re_stub_" + input.TransactionID.String()[:8],
		Status:              "refunded",
		RefundedAmountMinor: g.amounts[input.TransactionID],
		Currency:            currency,
	}, nil
}

func (g *stubPaymentGateway) setStatus(paymentID uuid.UUID, st paymentv1.PaymentStatus) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.statuses[paymentID] = st
}

func TestConcurrentQuotaEnforcementPreventsOverselling(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, newMemoryCheckinStore(), "test-secret", nil)

	eventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}

	tt, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Limited Free Pass",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      5,
	})
	if err != nil {
		t.Fatalf("CreateTicketType failed: %v", err)
	}

	const workers = 20
	var succeeded atomic.Int32
	var soldOut atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)

	for i := range workers {
		go func(idx int) {
			defer wg.Done()
			buyer := &auth.Claims{UserID: uuid.New(), Email: fmt.Sprintf("u%d@test.dev", idx), Role: domain.RoleVisitor}
			_, buyErr := svc.PurchaseTicket(ctx, buyer, service.PurchaseTicketInput{
				EventID:        eventID,
				TicketTypeID:   tt.ID,
				AttendeeName:   fmt.Sprintf("Buyer %d", idx),
				AttendeeEmail:  fmt.Sprintf("u%d@test.dev", idx),
				IdempotencyKey: fmt.Sprintf("idem-concurrent-%d", idx),
			})
			switch {
			case buyErr == nil:
				succeeded.Add(1)
			case errors.Is(buyErr, domain.ErrSoldOut):
				soldOut.Add(1)
			default:
				t.Errorf("unexpected purchase error: %v", buyErr)
			}
		}(i)
	}
	wg.Wait()

	if succeeded.Load() != 5 {
		t.Fatalf("expected exactly 5 tickets issued, got %d", succeeded.Load())
	}
	if soldOut.Load() != 15 {
		t.Fatalf("expected 15 ErrSoldOut responses, got %d", soldOut.Load())
	}
	if pub.countByRoutingKey(service.RoutingKeyTicketIssued) != 5 {
		t.Fatalf("expected 5 ticket.issued events published, got %d", pub.countByRoutingKey(service.RoutingKeyTicketIssued))
	}
}

func TestFreeTicketPurchasePublishesEventAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, newMemoryCheckinStore(), "test-secret", nil)

	eventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	tt, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Visitor Pass",
		PriceMinor: 0,
		Currency:   "USD",
		Quota:      10,
	})
	if err != nil {
		t.Fatalf("CreateTicketType failed: %v", err)
	}

	buyer := &auth.Claims{UserID: uuid.New(), Email: "visitor@xhibia.test", Role: domain.RoleVisitor}
	req := service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "Ada Lovelace",
		AttendeeEmail:  "ada@xhibia.test",
		IdempotencyKey: "free-idem-1",
	}

	first, err := svc.PurchaseTicket(ctx, buyer, req)
	if err != nil {
		t.Fatalf("first purchase failed: %v", err)
	}
	if first.Status != domain.TicketStatusIssued || first.QRToken == nil || *first.QRToken == "" {
		t.Fatalf("expected issued ticket with QR token, got status=%s qr=%v", first.Status, first.QRToken)
	}
	if first.PaymentID != nil {
		t.Fatalf("expected nil payment_id for free ticket")
	}

	// Idempotent retry returns the same ticket without re-publishing or consuming extra quota.
	second, err := svc.PurchaseTicket(ctx, buyer, req)
	if err != nil {
		t.Fatalf("idempotent retry failed: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("expected same ticket ID %s, got %s", first.ID, second.ID)
	}
	if pub.countByRoutingKey(service.RoutingKeyTicketIssued) != 1 {
		t.Fatalf("expected 1 ticket.issued publish, got %d", pub.countByRoutingKey(service.RoutingKeyTicketIssued))
	}
}

func TestPaidTicketFlowFinalizePaidFailedAndCompensation(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	pay := newStubPaymentGateway()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, pay, pub, newMemoryCheckinStore(), "test-secret", nil)

	eventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	tt, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "VIP Pass",
		PriceMinor: 50000,
		Currency:   "TRY",
		Quota:      2,
	})
	if err != nil {
		t.Fatalf("CreateTicketType failed: %v", err)
	}

	buyer := &auth.Claims{UserID: uuid.New(), Email: "vip@xhibia.test", Role: domain.RoleVisitor}

	// 1. Purchase paid ticket -> pending_payment + payment_id.
	t1, err := svc.PurchaseTicket(ctx, buyer, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "VIP One",
		AttendeeEmail:  "vip1@xhibia.test",
		IdempotencyKey: "paid-1",
	})
	if err != nil {
		t.Fatalf("paid purchase 1 failed: %v", err)
	}
	if t1.Status != domain.TicketStatusPendingPayment || t1.PaymentID == nil || t1.QRToken != nil {
		t.Fatalf("expected pending_payment with payment_id and no qr_token")
	}

	// Finalize while payment still PENDING -> ErrPaymentPending.
	if _, err := svc.FinalizeTicket(ctx, buyer, t1.ID); !errors.Is(err, domain.ErrPaymentPending) {
		t.Fatalf("expected ErrPaymentPending, got %v", err)
	}

	// Mark PAID and finalize -> issued + QR + RabbitMQ publish.
	pay.setStatus(*t1.PaymentID, paymentv1.PaymentStatus_PAID)
	issued, err := svc.FinalizeTicket(ctx, buyer, t1.ID)
	if err != nil {
		t.Fatalf("finalize PAID failed: %v", err)
	}
	if issued.Status != domain.TicketStatusIssued || issued.QRToken == nil {
		t.Fatalf("expected issued ticket with QR token")
	}
	if pub.countByRoutingKey(service.RoutingKeyTicketIssued) != 1 {
		t.Fatalf("expected 1 ticket.issued event, got %d", pub.countByRoutingKey(service.RoutingKeyTicketIssued))
	}

	// 2. Second paid ticket -> payment FAILS -> cancelled & quota released!
	t2, err := svc.PurchaseTicket(ctx, buyer, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "VIP Two",
		AttendeeEmail:  "vip2@xhibia.test",
		IdempotencyKey: "paid-2",
	})
	if err != nil {
		t.Fatalf("paid purchase 2 failed: %v", err)
	}
	pay.setStatus(*t2.PaymentID, paymentv1.PaymentStatus_FAILED)
	cancelled, err := svc.FinalizeTicket(ctx, buyer, t2.ID)
	if err != nil {
		t.Fatalf("finalize FAILED failed: %v", err)
	}
	if cancelled.Status != domain.TicketStatusCancelled {
		t.Fatalf("expected cancelled status, got %s", cancelled.Status)
	}

	// Verify quota was restored (remaining should be 1 out of 2).
	types, err := svc.ListActiveTicketTypes(ctx, eventID)
	if err != nil {
		t.Fatalf("ListActiveTicketTypes failed: %v", err)
	}
	if len(types) != 1 || types[0].Remaining != 1 {
		t.Fatalf("expected remaining_quota=1 after failed payment release, got %+v", types)
	}

	// 3. Payment gRPC failure triggers compensating quota release.
	pay.failCreate = true
	if _, err := svc.PurchaseTicket(ctx, buyer, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "VIP Three",
		AttendeeEmail:  "vip3@xhibia.test",
		IdempotencyKey: "paid-3",
	}); !errors.Is(err, domain.ErrPaymentUpstream) {
		t.Fatalf("expected ErrPaymentUpstream, got %v", err)
	}
	types, err = svc.ListActiveTicketTypes(ctx, eventID)
	if err != nil {
		t.Fatalf("ListActiveTicketTypes failed: %v", err)
	}
	if types[0].Remaining != 1 {
		t.Fatalf("expected remaining_quota=1 after gRPC failure compensation, got %d", types[0].Remaining)
	}
}

func TestKioskCheckInDoubleScanProtection(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	checkin := newMemoryCheckinStore()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, checkin, "test-secret", nil)

	eventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	tt, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "General Admission",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      10,
	})
	if err != nil {
		t.Fatalf("CreateTicketType failed: %v", err)
	}

	buyer := &auth.Claims{UserID: uuid.New(), Email: "attendee@xhibia.test", Role: domain.RoleVisitor}
	ticket, err := svc.PurchaseTicket(ctx, buyer, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "Grace Hopper",
		AttendeeEmail:  "grace@xhibia.test",
		IdempotencyKey: "checkin-1",
	})
	if err != nil {
		t.Fatalf("PurchaseTicket failed: %v", err)
	}

	kiosk := &auth.Claims{UserID: uuid.New(), Email: "gate1@xhibia.test", Role: domain.RoleKiosk, EventID: &eventID}

	// Sequential double-scan: first succeeds, second returns ErrAlreadyCheckedIn.
	badge, err := svc.ScanCheckIn(ctx, kiosk, service.CheckinScanInput{
		QRToken: *ticket.QRToken,
		EventID: eventID,
	})
	if err != nil {
		t.Fatalf("first scan failed: %v", err)
	}
	if badge.TicketID != ticket.ID || badge.AttendeeName != "Grace Hopper" || badge.TicketTypeName != "General Admission" {
		t.Fatalf("unexpected badge payload: %+v", badge)
	}

	if _, err := svc.ScanCheckIn(ctx, kiosk, service.CheckinScanInput{
		QRToken: *ticket.QRToken,
		EventID: eventID,
	}); !errors.Is(err, domain.ErrAlreadyCheckedIn) {
		t.Fatalf("expected ErrAlreadyCheckedIn on second scan, got %v", err)
	}

	// Concurrent 10-way scan on a fresh ticket: exactly 1 succeeds, 9 get ErrAlreadyCheckedIn.
	ticket2, err := svc.PurchaseTicket(ctx, buyer, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "Alan Turing",
		AttendeeEmail:  "alan@xhibia.test",
		IdempotencyKey: "checkin-2",
	})
	if err != nil {
		t.Fatalf("PurchaseTicket 2 failed: %v", err)
	}

	const scanners = 10
	var okCount atomic.Int32
	var conflictCount atomic.Int32
	var wg sync.WaitGroup
	wg.Add(scanners)
	for range scanners {
		go func() {
			defer wg.Done()
			_, scanErr := svc.ScanCheckIn(ctx, kiosk, service.CheckinScanInput{
				QRToken: *ticket2.QRToken,
				EventID: eventID,
			})
			switch {
			case scanErr == nil:
				okCount.Add(1)
			case errors.Is(scanErr, domain.ErrAlreadyCheckedIn):
				conflictCount.Add(1)
			default:
				t.Errorf("unexpected scan error: %v", scanErr)
			}
		}()
	}
	wg.Wait()

	if okCount.Load() != 1 || conflictCount.Load() != scanners-1 {
		t.Fatalf("expected 1 success and %d conflicts, got ok=%d conflict=%d", scanners-1, okCount.Load(), conflictCount.Load())
	}
}

func strPtr(s string) *string { return &s }

func TestTicketTypeSegmentMetadataValidationAndPropagation(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, newMemoryCheckinStore(), "test-secret", nil)

	eventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}

	// Reject > 10 perks.
	tooManyPerks := make([]string, 11)
	for i := range tooManyPerks {
		tooManyPerks[i] = fmt.Sprintf("Perk %d", i+1)
	}
	if _, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Too Many Perks",
		PriceMinor: 0,
		Currency:   "USD",
		Quota:      10,
		Perks:      tooManyPerks,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for >10 perks, got %v", err)
	}

	// Reject blank perk entry.
	if _, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Blank Perk",
		PriceMinor: 0,
		Currency:   "USD",
		Quota:      10,
		Perks:      []string{"Fast Track", "   "},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for blank perk, got %v", err)
	}

	// Reject badge_label > 50 chars.
	longLabel := "123456789012345678901234567890123456789012345678901"
	if _, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Long Label",
		PriceMinor: 0,
		Currency:   "USD",
		Quota:      10,
		BadgeLabel: &longLabel,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for badge_label > 50 chars, got %v", err)
	}

	// Valid creation trims metadata and propagates to tickets, RabbitMQ event, and check-in badge.
	tt, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "VIP Front Row",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      5,
		Section:    strPtr("  Front Stage  "),
		Perks:      []string{" VIP Lounge ", "Priority Entry"},
		BadgeLabel: strPtr("  VIP  "),
	})
	if err != nil {
		t.Fatalf("CreateTicketType failed: %v", err)
	}
	if tt.Section == nil || *tt.Section != "Front Stage" {
		t.Fatalf("expected trimmed section 'Front Stage', got %v", tt.Section)
	}
	if tt.BadgeLabel == nil || *tt.BadgeLabel != "VIP" {
		t.Fatalf("expected trimmed badge_label 'VIP', got %v", tt.BadgeLabel)
	}
	if len(tt.Perks) != 2 || tt.Perks[0] != "VIP Lounge" || tt.Perks[1] != "Priority Entry" {
		t.Fatalf("unexpected perks: %#v", tt.Perks)
	}

	buyer := &auth.Claims{UserID: uuid.New(), Email: "vip@xhibia.test", Role: domain.RoleVisitor}
	ticket, err := svc.PurchaseTicket(ctx, buyer, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "Linus Torvalds",
		AttendeeEmail:  "linus@xhibia.test",
		IdempotencyKey: "vip-meta-1",
	})
	if err != nil {
		t.Fatalf("PurchaseTicket failed: %v", err)
	}
	if ticket.Section == nil || *ticket.Section != "Front Stage" || ticket.BadgeLabel == nil || *ticket.BadgeLabel != "VIP" {
		t.Fatalf("expected ticket metadata propagated, got %+v", ticket)
	}

	rawEvent, ok := pub.lastByRoutingKey(service.RoutingKeyTicketIssued)
	if !ok {
		t.Fatalf("expected ticket.issued event to be published")
	}
	issuedEvt, ok := rawEvent.(domain.TicketIssuedEvent)
	if !ok {
		t.Fatalf("expected domain.TicketIssuedEvent payload, got %T", rawEvent)
	}
	if issuedEvt.TicketTypeName != "VIP Front Row" ||
		issuedEvt.Section == nil || *issuedEvt.Section != "Front Stage" ||
		issuedEvt.BadgeLabel == nil || *issuedEvt.BadgeLabel != "VIP" ||
		len(issuedEvt.Perks) != 2 {
		t.Fatalf("unexpected ticket.issued metadata: %+v", issuedEvt)
	}

	kiosk := &auth.Claims{UserID: uuid.New(), Email: "kiosk@xhibia.test", Role: domain.RoleKiosk, EventID: &eventID}
	badge, err := svc.ScanCheckIn(ctx, kiosk, service.CheckinScanInput{
		QRToken: *ticket.QRToken,
		EventID: eventID,
	})
	if err != nil {
		t.Fatalf("ScanCheckIn failed: %v", err)
	}
	if badge.Section == nil || *badge.Section != "Front Stage" ||
		badge.BadgeLabel == nil || *badge.BadgeLabel != "VIP" ||
		len(badge.Perks) != 2 {
		t.Fatalf("unexpected checkin badge metadata: %+v", badge)
	}
}

func intPtr(v int) *int             { return &v }
func timePtr(t time.Time) *time.Time { return &t }

func TestSalesWindowsPerUserLimitAndEventCapacity(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, newMemoryCheckinStore(), "test-secret", nil)

	eventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	buyer1 := &auth.Claims{UserID: uuid.New(), Email: "b1@xhibia.test", Role: domain.RoleVisitor}
	buyer2 := &auth.Claims{UserID: uuid.New(), Email: "b2@xhibia.test", Role: domain.RoleVisitor}
	buyer3 := &auth.Claims{UserID: uuid.New(), Email: "b3@xhibia.test", Role: domain.RoleVisitor}

	now := time.Now().UTC()

	// Reject invalid sales window (end <= start) and invalid max_per_user (< 1).
	if _, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:       eventID,
		Name:          "Bad Window",
		PriceMinor:    0,
		Currency:      "USD",
		Quota:         10,
		SalesStartsAt: timePtr(now.Add(2 * time.Hour)),
		SalesEndsAt:   timePtr(now.Add(1 * time.Hour)),
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when sales_ends_at <= sales_starts_at, got %v", err)
	}
	if _, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Bad Limit",
		PriceMinor: 0,
		Currency:   "USD",
		Quota:      10,
		MaxPerUser: intPtr(0),
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for max_per_user=0, got %v", err)
	}

	// 1. Future sales window -> ErrSalesNotStarted.
	futureTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:       eventID,
		Name:          "Future Tier",
		PriceMinor:    0,
		Currency:      "USD",
		Quota:         10,
		SalesStartsAt: timePtr(now.Add(1 * time.Hour)),
	})
	if err != nil {
		t.Fatalf("create future tier: %v", err)
	}
	if _, err := svc.PurchaseTicket(ctx, buyer1, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   futureTier.ID,
		AttendeeName:   "Early Buyer",
		AttendeeEmail:  "early@xhibia.test",
		IdempotencyKey: "win-future-1",
	}); !errors.Is(err, domain.ErrSalesNotStarted) {
		t.Fatalf("expected ErrSalesNotStarted, got %v", err)
	}

	// 2. Past sales window -> ErrSalesEnded.
	endedTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:       eventID,
		Name:          "Ended Tier",
		PriceMinor:    0,
		Currency:      "USD",
		Quota:         10,
		SalesStartsAt: timePtr(now.Add(-2 * time.Hour)),
		SalesEndsAt:   timePtr(now.Add(-1 * time.Minute)),
	})
	if err != nil {
		t.Fatalf("create ended tier: %v", err)
	}
	if _, err := svc.PurchaseTicket(ctx, buyer1, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   endedTier.ID,
		AttendeeName:   "Late Buyer",
		AttendeeEmail:  "late@xhibia.test",
		IdempotencyKey: "win-ended-1",
	}); !errors.Is(err, domain.ErrSalesEnded) {
		t.Fatalf("expected ErrSalesEnded, got %v", err)
	}

	// 3. Per-user purchase limit concurrency test (max_per_user = 1 with 8 concurrent requests).
	limitedTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "One Per Person Tier",
		PriceMinor: 0,
		Currency:   "USD",
		Quota:      20,
		MaxPerUser: intPtr(1),
	})
	if err != nil {
		t.Fatalf("create limited tier: %v", err)
	}

	var okCount atomic.Int32
	var limitCount atomic.Int32
	var wg sync.WaitGroup
	const attempts = 8
	wg.Add(attempts)
	for i := range attempts {
		go func(idx int) {
			defer wg.Done()
			_, buyErr := svc.PurchaseTicket(ctx, buyer1, service.PurchaseTicketInput{
				EventID:        eventID,
				TicketTypeID:   limitedTier.ID,
				AttendeeName:   "Same User",
				AttendeeEmail:  "b1@xhibia.test",
				IdempotencyKey: fmt.Sprintf("per-user-race-%d", idx),
			})
			switch {
			case buyErr == nil:
				okCount.Add(1)
			case errors.Is(buyErr, domain.ErrPerUserLimitReached):
				limitCount.Add(1)
			default:
				t.Errorf("unexpected error in per-user race: %v", buyErr)
			}
		}(i)
	}
	wg.Wait()
	if okCount.Load() != 1 || limitCount.Load() != attempts-1 {
		t.Fatalf("expected 1 ok and %d ErrPerUserLimitReached, got ok=%d limit=%d", attempts-1, okCount.Load(), limitCount.Load())
	}

	// 4. Event total capacity across two different tiers (already 1 sold above; set max_capacity=2).
	secondTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Second Tier",
		PriceMinor: 0,
		Currency:   "USD",
		Quota:      20,
	})
	if err != nil {
		t.Fatalf("create second tier: %v", err)
	}

	capRes, err := svc.SetEventCapacity(ctx, admin, eventID, intPtr(2))
	if err != nil {
		t.Fatalf("SetEventCapacity failed: %v", err)
	}
	if capRes.MaxCapacity == nil || *capRes.MaxCapacity != 2 || capRes.TotalSold != 1 || capRes.Remaining == nil || *capRes.Remaining != 1 {
		t.Fatalf("unexpected event capacity summary: %+v", capRes)
	}

	// Buyer 2 takes the 2nd (and final) seat via secondTier -> succeeds.
	if _, err := svc.PurchaseTicket(ctx, buyer2, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   secondTier.ID,
		AttendeeName:   "Buyer Two",
		AttendeeEmail:  "b2@xhibia.test",
		IdempotencyKey: "cap-seat-2",
	}); err != nil {
		t.Fatalf("expected 2nd seat to succeed, got %v", err)
	}

	// Buyer 3 tries limitedTier (which still has tier quota 19 left) -> blocked by ErrEventCapacityReached!
	if _, err := svc.PurchaseTicket(ctx, buyer3, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   limitedTier.ID,
		AttendeeName:   "Buyer Three",
		AttendeeEmail:  "b3@xhibia.test",
		IdempotencyKey: "cap-seat-3",
	}); !errors.Is(err, domain.ErrEventCapacityReached) {
		t.Fatalf("expected ErrEventCapacityReached across tiers, got %v", err)
	}

	// Clearing event capacity (max_capacity = nil) allows buyer 3 to purchase.
	cleared, err := svc.SetEventCapacity(ctx, admin, eventID, nil)
	if err != nil {
		t.Fatalf("clear event capacity: %v", err)
	}
	if cleared.MaxCapacity != nil || cleared.Remaining != nil || cleared.TotalSold != 2 {
		t.Fatalf("unexpected cleared capacity: %+v", cleared)
	}
	if _, err := svc.PurchaseTicket(ctx, buyer3, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   limitedTier.ID,
		AttendeeName:   "Buyer Three",
		AttendeeEmail:  "b3@xhibia.test",
		IdempotencyKey: "cap-seat-3-after-clear",
	}); err != nil {
		t.Fatalf("expected purchase after clearing capacity to succeed, got %v", err)
	}
}

func TestDeskSearchAttendeeEditBadgeReprintAndRedisConsistency(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	checkin := newMemoryCheckinStore()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, checkin, "test-secret", nil)

	eventID := uuid.New()
	otherEventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	kiosk := &auth.Claims{UserID: uuid.New(), Email: "desk@xhibia.test", Role: domain.RoleKiosk, EventID: &eventID}
	otherKiosk := &auth.Claims{UserID: uuid.New(), Email: "other@xhibia.test", Role: domain.RoleKiosk, EventID: &otherEventID}
	buyer := &auth.Claims{UserID: uuid.New(), Email: "buyer@xhibia.test", Role: domain.RoleVisitor}

	tt, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Exhibitor VIP",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      10,
		Section:    strPtr("VIP Hall"),
		BadgeLabel: strPtr("VIP"),
		Perks:      []string{"Lounge"},
	})
	if err != nil {
		t.Fatalf("CreateTicketType failed: %v", err)
	}

	ticket, err := svc.PurchaseTicket(ctx, buyer, service.PurchaseTicketInput{
		EventID:         eventID,
		TicketTypeID:    tt.ID,
		AttendeeName:    "Deniz Kaya",
		AttendeeEmail:   "deniz@acme.io",
		AttendeeCompany: strPtr("  Acme Robotics  "),
		AttendeeTitle:   strPtr("  CTO  "),
		IdempotencyKey:  "desk-test-1",
	})
	if err != nil {
		t.Fatalf("PurchaseTicket failed: %v", err)
	}
	if ticket.AttendeeCompany == nil || *ticket.AttendeeCompany != "Acme Robotics" ||
		ticket.AttendeeTitle == nil || *ticket.AttendeeTitle != "CTO" {
		t.Fatalf("expected trimmed company/title on ticket, got %+v", ticket)
	}

	// Cross-event kiosk is forbidden.
	if _, err := svc.ListDeskAttendees(ctx, otherKiosk, service.ListDeskAttendeesInput{EventID: eventID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for other event kiosk, got %v", err)
	}

	// Search by company (case-insensitive) + status=valid alias.
	found, err := svc.ListDeskAttendees(ctx, kiosk, service.ListDeskAttendeesInput{
		EventID: eventID,
		Query:   "robotics",
		Status:  "valid",
		Limit:   50,
	})
	if err != nil {
		t.Fatalf("ListDeskAttendees failed: %v", err)
	}
	if len(found) != 1 || found[0].TicketID != ticket.ID || found[0].BadgeLabel == nil || *found[0].BadgeLabel != "VIP" {
		t.Fatalf("unexpected desk search result: %+v", found)
	}

	// Update attendee name/company/title via desk endpoint.
	updated, err := svc.UpdateDeskAttendee(ctx, kiosk, service.UpdateDeskAttendeeInput{
		TicketID:        ticket.ID,
		SetName:         true,
		AttendeeName:    "Deniz Kaya-Demir",
		SetCompany:      true,
		AttendeeCompany: strPtr("Xhibia Labs"),
		SetTitle:        true,
		AttendeeTitle:   strPtr("VP Engineering"),
	})
	if err != nil {
		t.Fatalf("UpdateDeskAttendee failed: %v", err)
	}
	if updated.AttendeeName != "Deniz Kaya-Demir" ||
		updated.AttendeeCompany == nil || *updated.AttendeeCompany != "Xhibia Labs" ||
		updated.AttendeeTitle == nil || *updated.AttendeeTitle != "VP Engineering" {
		t.Fatalf("unexpected updated attendee: %+v", updated)
	}

	// Print badge with mark_checked_in=true -> reprint=false, marks checked_in & updates Redis.
	badge1, err := svc.PrintDeskBadge(ctx, kiosk, service.PrintDeskBadgeInput{
		TicketID:      ticket.ID,
		MarkCheckedIn: true,
	})
	if err != nil {
		t.Fatalf("first PrintDeskBadge failed: %v", err)
	}
	if badge1.Reprint || badge1.CheckedInAt == nil || badge1.AttendeeCompany == nil || *badge1.AttendeeCompany != "Xhibia Labs" {
		t.Fatalf("unexpected first desk badge: %+v", badge1)
	}

	// Subsequent kiosk QR scan must detect duplicate entry via Redis / DB (409 ErrAlreadyCheckedIn).
	if _, err := svc.ScanCheckIn(ctx, kiosk, service.CheckinScanInput{
		QRToken: *ticket.QRToken,
		EventID: eventID,
	}); !errors.Is(err, domain.ErrAlreadyCheckedIn) {
		t.Fatalf("expected ErrAlreadyCheckedIn on kiosk scan after desk check-in, got %v", err)
	}

	// Reprinting via desk succeeds with reprint=true (never 409).
	badge2, err := svc.PrintDeskBadge(ctx, kiosk, service.PrintDeskBadgeInput{
		TicketID:      ticket.ID,
		MarkCheckedIn: true,
	})
	if err != nil {
		t.Fatalf("reprint PrintDeskBadge failed: %v", err)
	}
	if !badge2.Reprint || badge2.CheckedInAt == nil {
		t.Fatalf("expected reprint=true on second desk badge print, got %+v", badge2)
	}
}

func TestWalkInTicketSalesValidationCapacityIdempotencyAndRedis(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	checkin := newMemoryCheckinStore()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, checkin, "test-secret", nil)

	eventID := uuid.New()
	otherEventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	kiosk := &auth.Claims{UserID: uuid.New(), Email: "desk@xhibia.test", Role: domain.RoleKiosk, EventID: &eventID}
	otherKiosk := &auth.Claims{UserID: uuid.New(), Email: "other@xhibia.test", Role: domain.RoleKiosk, EventID: &otherEventID}

	freeTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Standard Visitor",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      5,
		BadgeLabel: strPtr("Visitor"),
		Section:    strPtr("Main Hall"),
	})
	if err != nil {
		t.Fatalf("create free tier: %v", err)
	}
	paidTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "VIP Walk-in",
		PriceMinor: 75000,
		Currency:   "TRY",
		Quota:      2,
		BadgeLabel: strPtr("VIP"),
		Section:    strPtr("VIP Lounge"),
		Perks:      []string{"Fast Track"},
	})
	if err != nil {
		t.Fatalf("create paid tier: %v", err)
	}

	boolPtr := func(v bool) *bool { return &v }

	// Cross-event kiosk forbidden.
	if _, err := svc.CreateWalkInTicket(ctx, otherKiosk, service.CreateWalkInTicketInput{
		EventID:        eventID,
		TicketTypeID:   freeTier.ID,
		AttendeeName:   "Blocked User",
		AttendeeEmail:  "blocked@xhibia.test",
		PaymentMethod:  "free",
		MarkCheckedIn:  boolPtr(true),
		IdempotencyKey: "walkin-forbidden",
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for cross-event kiosk, got %v", err)
	}

	// Payment method mismatch: cash on free tier -> ErrInvalidInput; free on paid tier -> ErrInvalidInput.
	if _, err := svc.CreateWalkInTicket(ctx, kiosk, service.CreateWalkInTicketInput{
		EventID:        eventID,
		TicketTypeID:   freeTier.ID,
		AttendeeName:   "Mismatch One",
		AttendeeEmail:  "m1@xhibia.test",
		PaymentMethod:  "cash",
		MarkCheckedIn:  boolPtr(true),
		IdempotencyKey: "walkin-mismatch-1",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for cash on free tier, got %v", err)
	}
	if _, err := svc.CreateWalkInTicket(ctx, kiosk, service.CreateWalkInTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Mismatch Two",
		AttendeeEmail:  "m2@xhibia.test",
		PaymentMethod:  "free",
		MarkCheckedIn:  boolPtr(true),
		IdempotencyKey: "walkin-mismatch-2",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for free on paid tier, got %v", err)
	}

	// Set event capacity = 3 so we can verify capacity across tiers.
	maxCap := 3
	if _, err := svc.SetEventCapacity(ctx, admin, eventID, &maxCap); err != nil {
		t.Fatalf("set event capacity: %v", err)
	}

	// 1. Free walk-in with mark_checked_in = false -> status issued, checked_in_at nil.
	freeBadge, err := svc.CreateWalkInTicket(ctx, kiosk, service.CreateWalkInTicketInput{
		EventID:         eventID,
		TicketTypeID:    freeTier.ID,
		AttendeeName:    "Ali Free",
		AttendeeEmail:   "ali@free.test",
		AttendeeCompany: strPtr("  Free Co  "),
		AttendeeTitle:   strPtr("  Guest  "),
		PaymentMethod:   "free",
		MarkCheckedIn:   boolPtr(false),
		IdempotencyKey:  "walkin-free-1",
	})
	if err != nil {
		t.Fatalf("free walk-in failed: %v", err)
	}
	if freeBadge.CheckedInAt != nil || freeBadge.PaymentChannel != domain.PaymentChannelFree || freeBadge.Reprint || freeBadge.QRToken == nil {
		t.Fatalf("unexpected free walk-in badge: %+v", freeBadge)
	}
	if freeBadge.AttendeeCompany == nil || *freeBadge.AttendeeCompany != "Free Co" {
		t.Fatalf("expected trimmed company, got %+v", freeBadge.AttendeeCompany)
	}

	// 2. Paid Cash walk-in with mark_checked_in omitted (defaults to true) -> checked_in immediately + Redis updated.
	cashBadge, err := svc.CreateWalkInTicket(ctx, kiosk, service.CreateWalkInTicketInput{
		EventID:         eventID,
		TicketTypeID:    paidTier.ID,
		AttendeeName:    "Ece Cash",
		AttendeeEmail:   "ece@cash.test",
		AttendeeCompany: strPtr("Cash Corp"),
		AttendeeTitle:   strPtr("CFO"),
		PaymentMethod:   "cash",
		IdempotencyKey:  "walkin-cash-1",
	})
	if err != nil {
		t.Fatalf("cash walk-in failed: %v", err)
	}
	if cashBadge.CheckedInAt == nil || cashBadge.PaymentChannel != domain.PaymentChannelCash || cashBadge.Reprint || cashBadge.QRToken == nil {
		t.Fatalf("unexpected cash walk-in badge: %+v", cashBadge)
	}
	// Duplicate scan via kiosk must fail with ErrAlreadyCheckedIn (Redis + DB consistent).
	if _, err := svc.ScanCheckIn(ctx, kiosk, service.CheckinScanInput{
		QRToken: *cashBadge.QRToken,
		EventID: eventID,
	}); !errors.Is(err, domain.ErrAlreadyCheckedIn) {
		t.Fatalf("expected ErrAlreadyCheckedIn after checked-in walk-in, got %v", err)
	}

	// Idempotent replay with same key returns same ticket without consuming extra quota or publishing again.
	pubCountBefore := pub.countByRoutingKey("ticket.issued")
	replayBadge, err := svc.CreateWalkInTicket(ctx, kiosk, service.CreateWalkInTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Ece Cash",
		AttendeeEmail:  "ece@cash.test",
		PaymentMethod:  "cash",
		MarkCheckedIn:  boolPtr(true),
		IdempotencyKey: "walkin-cash-1",
	})
	if err != nil {
		t.Fatalf("idempotent walk-in replay failed: %v", err)
	}
	if replayBadge.TicketID != cashBadge.TicketID {
		t.Fatalf("expected same ticket id on replay, got %s vs %s", replayBadge.TicketID, cashBadge.TicketID)
	}
	if pub.countByRoutingKey("ticket.issued") != pubCountBefore {
		t.Fatalf("expected no duplicate ticket.issued publish on idempotent replay")
	}

	// 3. Paid POS walk-in fills paid tier quota (2/2) and event capacity (3/3).
	posBadge, err := svc.CreateWalkInTicket(ctx, kiosk, service.CreateWalkInTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Can POS",
		AttendeeEmail:  "can@pos.test",
		PaymentMethod:  "pos",
		MarkCheckedIn:  boolPtr(true),
		IdempotencyKey: "walkin-pos-1",
	})
	if err != nil {
		t.Fatalf("pos walk-in failed: %v", err)
	}
	if posBadge.PaymentChannel != domain.PaymentChannelPOS {
		t.Fatalf("expected payment_channel=pos, got %s", posBadge.PaymentChannel)
	}

	// 4. Event capacity (3/3) now blocks even the free tier which still has quota.
	if _, err := svc.CreateWalkInTicket(ctx, kiosk, service.CreateWalkInTicketInput{
		EventID:        eventID,
		TicketTypeID:   freeTier.ID,
		AttendeeName:   "Overflow Free",
		AttendeeEmail:  "overflow@free.test",
		PaymentMethod:  "free",
		MarkCheckedIn:  boolPtr(true),
		IdempotencyKey: "walkin-overflow-cap",
	}); !errors.Is(err, domain.ErrEventCapacityReached) {
		t.Fatalf("expected ErrEventCapacityReached, got %v", err)
	}

	// Clear event capacity -> paid tier still enforces its own quota (2/2 -> ErrSoldOut).
	if _, err := svc.SetEventCapacity(ctx, admin, eventID, nil); err != nil {
		t.Fatalf("clear capacity: %v", err)
	}
	if _, err := svc.CreateWalkInTicket(ctx, kiosk, service.CreateWalkInTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Overflow Paid",
		AttendeeEmail:  "overflow@paid.test",
		PaymentMethod:  "cash",
		MarkCheckedIn:  boolPtr(true),
		IdempotencyKey: "walkin-overflow-tier",
	}); !errors.Is(err, domain.ErrSoldOut) {
		t.Fatalf("expected ErrSoldOut on full paid tier, got %v", err)
	}

	if pub.countByRoutingKey("ticket.issued") != 3 {
		t.Fatalf("expected 3 ticket.issued events published for 3 walk-ins, got %d", pub.countByRoutingKey("ticket.issued"))
	}
}

func TestHandleExhibitorPassRequestedStaffInviteeAndIdempotency(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	checkin := newMemoryCheckinStore()
	pub := &spyPublisher{}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, checkin, "test-secret", nil)

	eventID := uuid.New()
	exhibitorID := uuid.New()

	// 1. Staff pass -> system "Exhibitor Staff Pass", badge_label="Exhibitor", company defaults to exhibitor_name.
	staffTicket, replay, err := svc.HandleExhibitorPassRequested(ctx, domain.ExhibitorPassRequestedEvent{
		EventType:      "exhibitor.pass_requested",
		IdempotencyKey: "exhibitor-staff:111",
		EventID:        eventID,
		ExhibitorID:    exhibitorID,
		ExhibitorName:  "Helios Robotics",
		PassKind:       domain.PassKindStaff,
		AttendeeName:   "Elif Staff",
		AttendeeEmail:  "elif@helios.io",
		AttendeeTitle:  strPtr("Booth Manager"),
	})
	if err != nil {
		t.Fatalf("HandleExhibitorPassRequested (staff) failed: %v", err)
	}
	if replay || staffTicket.TicketTypeName != "Exhibitor Staff Pass" ||
		staffTicket.BadgeLabel == nil || *staffTicket.BadgeLabel != "Exhibitor" ||
		staffTicket.AttendeeCompany == nil || *staffTicket.AttendeeCompany != "Helios Robotics" ||
		staffTicket.PaymentChannel != domain.PaymentChannelFree ||
		staffTicket.Status != domain.TicketStatusIssued || staffTicket.QRToken == nil {
		t.Fatalf("unexpected staff ticket: %+v", staffTicket)
	}

	// Verify ticket.issued published with pass_kind=staff & invited_by="Helios Robotics".
	lastStaff, ok := pub.lastByRoutingKey(service.RoutingKeyTicketIssued)
	if !ok {
		t.Fatalf("expected ticket.issued published for staff")
	}
	staffEvt, ok := lastStaff.(domain.TicketIssuedEvent)
	if !ok || staffEvt.PassKind != "staff" || staffEvt.InvitedBy == nil || *staffEvt.InvitedBy != "Helios Robotics" {
		t.Fatalf("unexpected staff ticket.issued payload: %+v", lastStaff)
	}

	// 2. Idempotent redelivery of same staff message -> returns same ticket, no duplicate ticket.issued publish.
	replayedTicket, wasReplay, err := svc.HandleExhibitorPassRequested(ctx, domain.ExhibitorPassRequestedEvent{
		EventType:      "exhibitor.pass_requested",
		IdempotencyKey: "exhibitor-staff:111",
		EventID:        eventID,
		ExhibitorID:    exhibitorID,
		ExhibitorName:  "Helios Robotics",
		PassKind:       domain.PassKindStaff,
		AttendeeName:   "Elif Staff",
		AttendeeEmail:  "elif@helios.io",
	})
	if err != nil || !wasReplay || replayedTicket.ID != staffTicket.ID {
		t.Fatalf("expected idempotent replay returning same ticket, got ticket=%+v replay=%v err=%v", replayedTicket, wasReplay, err)
	}
	if pub.countByRoutingKey(service.RoutingKeyTicketIssued) != 1 {
		t.Fatalf("expected still 1 ticket.issued after redelivery, got %d", pub.countByRoutingKey(service.RoutingKeyTicketIssued))
	}

	// 3. Invitee pass -> system "Exhibitor Guest Invitation", badge_label="Guest", preserves invitee company/title.
	inviteeTicket, invReplay, err := svc.HandleExhibitorPassRequested(ctx, domain.ExhibitorPassRequestedEvent{
		EventType:       "exhibitor.pass_requested",
		IdempotencyKey:  "exhibitor-invitee:222",
		EventID:         eventID,
		ExhibitorID:     exhibitorID,
		ExhibitorName:   "Helios Robotics",
		PassKind:        domain.PassKindInvitee,
		AttendeeName:    "Deniz Guest",
		AttendeeEmail:   "deniz@partner.io",
		AttendeeCompany: strPtr("Partner Corp"),
		AttendeeTitle:   strPtr("CTO"),
	})
	if err != nil {
		t.Fatalf("HandleExhibitorPassRequested (invitee) failed: %v", err)
	}
	if invReplay || inviteeTicket.TicketTypeName != "Exhibitor Guest Invitation" ||
		inviteeTicket.BadgeLabel == nil || *inviteeTicket.BadgeLabel != "Guest" ||
		inviteeTicket.AttendeeCompany == nil || *inviteeTicket.AttendeeCompany != "Partner Corp" {
		t.Fatalf("unexpected invitee ticket: %+v", inviteeTicket)
	}
	lastInv, _ := pub.lastByRoutingKey(service.RoutingKeyTicketIssued)
	invEvt := lastInv.(domain.TicketIssuedEvent)
	if invEvt.PassKind != "invitee" || invEvt.InvitedBy == nil || *invEvt.InvitedBy != "Helios Robotics" {
		t.Fatalf("unexpected invitee ticket.issued payload: %+v", invEvt)
	}

	// System ticket types must stay hidden from public active ticket types list.
	publicTiers, err := svc.ListActiveTicketTypes(ctx, eventID)
	if err != nil || len(publicTiers) != 0 {
		t.Fatalf("expected system exhibitor pass tiers to remain hidden from public checkout, got %+v (%v)", publicTiers, err)
	}

	// Invalid pass_kind rejected with ErrInvalidInput.
	if _, _, err := svc.HandleExhibitorPassRequested(ctx, domain.ExhibitorPassRequestedEvent{
		IdempotencyKey: "bad-kind",
		EventID:        eventID,
		ExhibitorID:    exhibitorID,
		ExhibitorName:  "Helios Robotics",
		PassKind:       "invalid",
		AttendeeName:   "Test",
		AttendeeEmail:  "test@example.com",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid pass_kind, got %v", err)
	}
}

func TestPromoCodesLifecycleValidationDiscountsAndConcurrency(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	payments := newStubPaymentGateway()
	pub := &spyPublisher{}
	checkin := newMemoryCheckinStore()
	svc := service.NewTicketingService(store, payments, pub, checkin, "promo-secret", nil)

	eventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	visitor := &auth.Claims{UserID: uuid.New(), Email: "visitor@xhibia.test", Role: domain.RoleVisitor}

	paidTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "VIP Pass",
		PriceMinor: 10000,
		Currency:   "TRY",
		Quota:      50,
	})
	if err != nil {
		t.Fatalf("create paid tier: %v", err)
	}

	// 1. Create 20% promo code (trimmed & uppercased) and verify duplicate rejection.
	maxOne := 1
	pctPromo, err := svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "  welcome20  ",
		DiscountType:  "percentage",
		DiscountValue: 20,
		MaxUses:       &maxOne,
	})
	if err != nil {
		t.Fatalf("create percentage promo: %v", err)
	}
	if pctPromo.Code != "WELCOME20" || pctPromo.DiscountType != domain.DiscountTypePercentage {
		t.Fatalf("unexpected promo: %+v", pctPromo)
	}
	if _, err := svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "WELCOME20",
		DiscountType:  "percentage",
		DiscountValue: 10,
	}); !errors.Is(err, domain.ErrDuplicatePromoCode) {
		t.Fatalf("expected ErrDuplicatePromoCode, got %v", err)
	}

	// Invalid percentage (>100) rejected.
	if _, err := svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "BAD101",
		DiscountType:  "percentage",
		DiscountValue: 101,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for percentage > 100, got %v", err)
	}

	// 2. Validate 20% promo code -> 10000 -> 2000 discount -> 8000 final.
	valRes, err := svc.ValidatePromoCode(ctx, service.ValidatePromoCodeInput{
		EventID:      eventID,
		TicketTypeID: paidTier.ID,
		Code:         "welcome20",
	})
	if err != nil {
		t.Fatalf("validate WELCOME20: %v", err)
	}
	if valRes.OriginalPriceMinor != 10000 || valRes.DiscountMinor != 2000 || valRes.FinalPriceMinor != 8000 {
		t.Fatalf("unexpected validation result: %+v", valRes)
	}

	// 3. Purchase with 20% promo -> charges 8000 via gRPC, persists promo_code_id/discount/final_price.
	code20 := "welcome20"
	discountedTicket, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Discount Buyer",
		AttendeeEmail:  "buyer@xhibia.test",
		PromoCode:      &code20,
		IdempotencyKey: "promo-pct-1",
	})
	if err != nil {
		t.Fatalf("purchase with WELCOME20 failed: %v", err)
	}
	if discountedTicket.Status != domain.TicketStatusPendingPayment ||
		discountedTicket.DiscountMinor != 2000 ||
		discountedTicket.FinalPriceMinor == nil || *discountedTicket.FinalPriceMinor != 8000 ||
		discountedTicket.PromoCodeID == nil || *discountedTicket.PromoCodeID != pctPromo.ID {
		t.Fatalf("unexpected discounted ticket: %+v", discountedTicket)
	}
	if payments.createCalls != 1 || payments.lastAmount != 8000 {
		t.Fatalf("expected gRPC CreatePaymentIntent called once with 8000, got calls=%d amount=%d", payments.createCalls, payments.lastAmount)
	}

	// Second purchase with exhausted max_uses=1 -> ErrPromoQuotaExceeded.
	if _, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Second Buyer",
		AttendeeEmail:  "buyer2@xhibia.test",
		PromoCode:      &code20,
		IdempotencyKey: "promo-pct-2",
	}); !errors.Is(err, domain.ErrPromoQuotaExceeded) {
		t.Fatalf("expected ErrPromoQuotaExceeded on second use, got %v", err)
	}

	// 4. Fixed amount promo (2500 minor units) -> charges 7500.
	_, err = svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "FLAT25",
		DiscountType:  "fixed",
		DiscountValue: 2500,
	})
	if err != nil {
		t.Fatalf("create fixed promo: %v", err)
	}
	codeFlat := "FLAT25"
	flatTicket, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Flat Buyer",
		AttendeeEmail:  "flat@xhibia.test",
		PromoCode:      &codeFlat,
		IdempotencyKey: "promo-flat-1",
	})
	if err != nil {
		t.Fatalf("purchase with FLAT25 failed: %v", err)
	}
	if flatTicket.DiscountMinor != 2500 || flatTicket.FinalPriceMinor == nil || *flatTicket.FinalPriceMinor != 7500 || payments.lastAmount != 7500 {
		t.Fatalf("unexpected flat discounted ticket: %+v (lastAmount=%d)", flatTicket, payments.lastAmount)
	}

	// 5. 100% discount promo -> skips gRPC payment, issues immediately with payment_channel="free".
	callsBeforeFree := payments.createCalls
	_, err = svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "VIPFREE100",
		DiscountType:  "percentage",
		DiscountValue: 100,
	})
	if err != nil {
		t.Fatalf("create 100%% promo: %v", err)
	}
	codeFree := "VIPFREE100"
	freeTicket, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Comp VIP",
		AttendeeEmail:  "comp@xhibia.test",
		PromoCode:      &codeFree,
		IdempotencyKey: "promo-free-100",
	})
	if err != nil {
		t.Fatalf("purchase with VIPFREE100 failed: %v", err)
	}
	if freeTicket.Status != domain.TicketStatusIssued ||
		freeTicket.PaymentChannel != domain.PaymentChannelFree ||
		freeTicket.QRToken == nil ||
		freeTicket.DiscountMinor != 10000 ||
		freeTicket.FinalPriceMinor == nil || *freeTicket.FinalPriceMinor != 0 {
		t.Fatalf("expected immediate free issued ticket, got %+v", freeTicket)
	}
	if payments.createCalls != callsBeforeFree {
		t.Fatalf("expected gRPC payment skipped for 100%% discount, calls jumped from %d to %d", callsBeforeFree, payments.createCalls)
	}

	// 6. Expired & Inactive promos fail cleanly.
	past := time.Now().UTC().Add(-1 * time.Hour)
	_, err = svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "EXPIRED10",
		DiscountType:  "percentage",
		DiscountValue: 10,
		ExpiresAt:     &past,
	})
	if err != nil {
		t.Fatalf("create expired promo: %v", err)
	}
	if _, err := svc.ValidatePromoCode(ctx, service.ValidatePromoCodeInput{
		EventID: eventID, TicketTypeID: paidTier.ID, Code: "EXPIRED10",
	}); !errors.Is(err, domain.ErrPromoExpired) {
		t.Fatalf("expected ErrPromoExpired, got %v", err)
	}

	inactiveFlag := false
	inactivePromo, err := svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "OFF50",
		DiscountType:  "percentage",
		DiscountValue: 50,
		IsActive:      &inactiveFlag,
	})
	if err != nil {
		t.Fatalf("create inactive promo: %v", err)
	}
	if _, err := svc.ValidatePromoCode(ctx, service.ValidatePromoCodeInput{
		EventID: eventID, TicketTypeID: paidTier.ID, Code: "OFF50",
	}); !errors.Is(err, domain.ErrPromoInactive) {
		t.Fatalf("expected ErrPromoInactive, got %v", err)
	}

	// Reactivate via UpdatePromoCode and verify it validates.
	reactivated, err := svc.UpdatePromoCode(ctx, admin, service.UpdatePromoCodeInput{
		PromoCodeID: inactivePromo.ID,
		SetIsActive: true,
		IsActive:    true,
	})
	if err != nil || !reactivated.IsActive {
		t.Fatalf("expected reactivated promo, got %+v (%v)", reactivated, err)
	}

	// 7. Concurrency test: 20 goroutines competing for max_uses=3 on a 100% promo.
	maxThree := 3
	_, err = svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "RACE3",
		DiscountType:  "percentage",
		DiscountValue: 100,
		MaxUses:       &maxThree,
	})
	if err != nil {
		t.Fatalf("create RACE3 promo: %v", err)
	}
	const workers = 20
	var okCount atomic.Int32
	var quotaCount atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := range workers {
		go func(idx int) {
			defer wg.Done()
			raceCode := "RACE3"
			_, purchaseErr := svc.PurchaseTicket(ctx, &auth.Claims{
				UserID: uuid.New(),
				Email:  fmt.Sprintf("r%d@xhibia.test", idx),
				Role:   domain.RoleVisitor,
			}, service.PurchaseTicketInput{
				EventID:        eventID,
				TicketTypeID:   paidTier.ID,
				AttendeeName:   fmt.Sprintf("Racer %d", idx),
				AttendeeEmail:  fmt.Sprintf("r%d@xhibia.test", idx),
				PromoCode:      &raceCode,
				IdempotencyKey: fmt.Sprintf("promo-race-%d", idx),
			})
			switch {
			case purchaseErr == nil:
				okCount.Add(1)
			case errors.Is(purchaseErr, domain.ErrPromoQuotaExceeded):
				quotaCount.Add(1)
			default:
				t.Errorf("unexpected race error: %v", purchaseErr)
			}
		}(i)
	}
	wg.Wait()
	if okCount.Load() != 3 || quotaCount.Load() != workers-3 {
		t.Fatalf("expected 3 successes and %d quota_exceeded, got ok=%d quota=%d", workers-3, okCount.Load(), quotaCount.Load())
	}
}

func TestCancelTicketRefundsOnlineReleasesQuotaPromoAndPublishesEvent(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	gw := newStubPaymentGateway()
	pub := &spyPublisher{}
	checkin := newMemoryCheckinStore()
	svc := service.NewTicketingService(store, gw, pub, checkin, "test-secret", nil)

	eventID := uuid.New()
	otherEventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	orgScoped := &auth.Claims{UserID: uuid.New(), Email: "org@xhibia.test", Role: domain.RoleOrganizer, EventID: &eventID}
	otherOrg := &auth.Claims{UserID: uuid.New(), Email: "other-org@xhibia.test", Role: domain.RoleOrganizer, EventID: &otherEventID}
	kioskScoped := &auth.Claims{UserID: uuid.New(), Email: "kiosk@xhibia.test", Role: domain.RoleKiosk, EventID: &eventID}
	owner := &auth.Claims{UserID: uuid.New(), Email: "owner@xhibia.test", Role: domain.RoleVisitor}
	stranger := &auth.Claims{UserID: uuid.New(), Email: "stranger@xhibia.test", Role: domain.RoleVisitor}

	paidTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "VIP Pass",
		PriceMinor: 25000,
		Currency:   "TRY",
		Quota:      5,
	})
	if err != nil {
		t.Fatalf("create paid tier: %v", err)
	}
	freeTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Free Pass",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      5,
	})
	if err != nil {
		t.Fatalf("create free tier: %v", err)
	}

	maxOne := 1
	_, err = svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "REFUND20",
		DiscountType:  "percentage",
		DiscountValue: 20,
		MaxUses:       &maxOne,
	})
	if err != nil {
		t.Fatalf("create promo: %v", err)
	}

	// Purchase paid ticket with promo code -> 20000 TRY charged.
	promoStr := "REFUND20"
	pending, err := svc.PurchaseTicket(ctx, owner, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Owner Buyer",
		AttendeeEmail:  "owner@xhibia.test",
		PromoCode:      &promoStr,
		IdempotencyKey: "cancel-paid-1",
	})
	if err != nil || pending.PaymentID == nil {
		t.Fatalf("purchase paid ticket failed: %+v (%v)", pending, err)
	}
	gw.setStatus(*pending.PaymentID, paymentv1.PaymentStatus_PAID)
	issued, err := svc.FinalizeTicket(ctx, owner, pending.ID)
	if err != nil || issued.Status != domain.TicketStatusIssued || issued.QRToken == nil {
		t.Fatalf("finalize ticket failed: %+v (%v)", issued, err)
	}

	// Unauthorized stranger & wrong-event organizer receive ErrForbidden.
	if _, err := svc.CancelTicket(ctx, stranger, service.CancelTicketInput{TicketID: issued.ID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for stranger, got %v", err)
	}
	if _, err := svc.CancelTicket(ctx, otherOrg, service.CancelTicketInput{TicketID: issued.ID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for wrong-event organizer, got %v", err)
	}

	// Owner cancels paid ticket with reason -> calls RefundPayment, releases quota + promo, clears Redis, publishes event.
	reason := "Schedule changed"
	_ = checkin.MarkCheckedIn(ctx, *issued.QRToken, time.Hour) // seed stale marker to verify ClearCheckIn
	cancelled, err := svc.CancelTicket(ctx, owner, service.CancelTicketInput{
		TicketID: issued.ID,
		Reason:   &reason,
	})
	if err != nil {
		t.Fatalf("owner cancel failed: %v", err)
	}
	if cancelled.Status != domain.TicketStatusCancelled {
		t.Fatalf("expected cancelled status, got %s", cancelled.Status)
	}
	if cancelled.RefundID == nil || !strings.HasPrefix(*cancelled.RefundID, "re_stub_") {
		t.Fatalf("expected refund_id, got %+v", cancelled.RefundID)
	}
	if cancelled.RefundedAmountMinor != 20000 || cancelled.RefundStatus != "refunded" || cancelled.Currency != "TRY" {
		t.Fatalf("unexpected refund details: %+v", cancelled)
	}
	if gw.refundCalls != 1 || gw.lastRefundInput.IdempotencyKey != "refund:"+issued.ID.String() {
		t.Fatalf("unexpected gRPC RefundPayment call: calls=%d input=%+v", gw.refundCalls, gw.lastRefundInput)
	}

	// Redis check-in marker cleared.
	if stillMarked, _ := checkin.IsCheckedIn(ctx, *issued.QRToken); stillMarked {
		t.Fatalf("expected redis checkin marker cleared on cancel")
	}

	// Tier sold_count and promo used_count decremented back to 0.
	tiers, _ := svc.ListActiveTicketTypes(ctx, eventID)
	for _, tt := range tiers {
		if tt.ID == paidTier.ID && tt.SoldCount != 0 {
			t.Fatalf("expected paid tier sold_count=0 after cancel, got %d", tt.SoldCount)
		}
	}
	promos, _ := svc.ListPromoCodes(ctx, admin, eventID)
	if len(promos) != 1 || promos[0].UsedCount != 0 {
		t.Fatalf("expected promo used_count=0 after cancel, got %+v", promos)
	}

	// ticket.cancelled RabbitMQ event published.
	if pub.countByRoutingKey(service.RoutingKeyTicketCancelled) != 1 {
		t.Fatalf("expected 1 ticket.cancelled event, got %d", pub.countByRoutingKey(service.RoutingKeyTicketCancelled))
	}
	rawEv, ok := pub.lastByRoutingKey(service.RoutingKeyTicketCancelled)
	if !ok {
		t.Fatalf("missing ticket.cancelled payload")
	}
	cancelEv, ok := rawEv.(domain.TicketCancelledEvent)
	if !ok || cancelEv.RefundedAmountMinor != 20000 || cancelEv.RefundID == nil || cancelEv.Reason == nil || *cancelEv.Reason != reason {
		t.Fatalf("unexpected ticket.cancelled payload: %+v", rawEv)
	}

	// Second cancellation returns ErrTicketAlreadyCancelled.
	if _, err := svc.CancelTicket(ctx, owner, service.CancelTicketInput{TicketID: issued.ID}); !errors.Is(err, domain.ErrTicketAlreadyCancelled) {
		t.Fatalf("expected ErrTicketAlreadyCancelled, got %v", err)
	}

	// QR scan on cancelled ticket is rejected.
	if _, err := svc.ScanCheckIn(ctx, kioskScoped, service.CheckinScanInput{QRToken: *issued.QRToken, EventID: eventID}); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState scanning cancelled ticket, got %v", err)
	}

	// Staff (organizer / kiosk) can cancel a free ticket without calling RefundPayment; checked-in ticket cannot be cancelled.
	freeT1, err := svc.PurchaseTicket(ctx, owner, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   freeTier.ID,
		AttendeeName:   "Free Guest 1",
		AttendeeEmail:  "free1@xhibia.test",
		IdempotencyKey: "cancel-free-1",
	})
	if err != nil {
		t.Fatalf("purchase free1: %v", err)
	}
	freeRes, err := svc.CancelTicket(ctx, orgScoped, service.CancelTicketInput{TicketID: freeT1.ID})
	if err != nil || freeRes.Status != domain.TicketStatusCancelled || freeRes.RefundID != nil || freeRes.RefundedAmountMinor != 0 {
		t.Fatalf("expected clean free cancel by organizer, got %+v (%v)", freeRes, err)
	}
	if gw.refundCalls != 1 {
		t.Fatalf("expected no RefundPayment call for free ticket, got %d", gw.refundCalls)
	}

	freeT2, err := svc.PurchaseTicket(ctx, owner, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   freeTier.ID,
		AttendeeName:   "Checked-In Guest",
		AttendeeEmail:  "free2@xhibia.test",
		IdempotencyKey: "cancel-free-2",
	})
	if err != nil || freeT2.QRToken == nil {
		t.Fatalf("purchase free2: %v", err)
	}
	if _, err := svc.ScanCheckIn(ctx, kioskScoped, service.CheckinScanInput{QRToken: *freeT2.QRToken, EventID: eventID}); err != nil {
		t.Fatalf("checkin free2: %v", err)
	}
	if _, err := svc.CancelTicket(ctx, kioskScoped, service.CancelTicketInput{TicketID: freeT2.ID}); !errors.Is(err, domain.ErrCannotCancelCheckedInTicket) {
		t.Fatalf("expected ErrCannotCancelCheckedInTicket, got %v", err)
	}
}

func TestWaitlistLifecycleAndFIFOCancellationPromotion(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	gw := newStubPaymentGateway()
	pub := &spyPublisher{}
	checkin := newMemoryCheckinStore()
	svc := service.NewTicketingService(store, gw, pub, checkin, "test-secret", nil)

	eventID := uuid.New()
	otherEventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	org := &auth.Claims{UserID: uuid.New(), Email: "org@xhibia.test", Role: domain.RoleOrganizer, EventID: &eventID}
	otherOrg := &auth.Claims{UserID: uuid.New(), Email: "other-org@xhibia.test", Role: domain.RoleOrganizer, EventID: &otherEventID}
	userA := &auth.Claims{UserID: uuid.New(), Email: "usera@xhibia.test", Role: domain.RoleVisitor}
	userB := &auth.Claims{UserID: uuid.New(), Email: "userb@xhibia.test", Role: domain.RoleVisitor}
	userC := &auth.Claims{UserID: uuid.New(), Email: "userc@xhibia.test", Role: domain.RoleVisitor}
	userD := &auth.Claims{UserID: uuid.New(), Email: "userd@xhibia.test", Role: domain.RoleVisitor}

	tier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Limited Pass",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      1,
	})
	if err != nil {
		t.Fatalf("create tier: %v", err)
	}

	// Tier is not sold out yet -> ErrTierNotSoldOut.
	if _, err := svc.JoinWaitlist(ctx, userB, service.JoinWaitlistInput{
		TicketTypeID: tier.ID,
		AttendeeName: "User B",
	}); !errors.Is(err, domain.ErrTierNotSoldOut) {
		t.Fatalf("expected ErrTierNotSoldOut before quota filled, got %v", err)
	}

	// User A fills the single spot.
	ticketA, err := svc.PurchaseTicket(ctx, userA, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tier.ID,
		AttendeeName:   "User A",
		AttendeeEmail:  "usera@xhibia.test",
		IdempotencyKey: "waitlist-fill-1",
	})
	if err != nil {
		t.Fatalf("purchase by userA: %v", err)
	}

	// User B joins -> position 1.
	entryB, err := svc.JoinWaitlist(ctx, userB, service.JoinWaitlistInput{
		TicketTypeID:  tier.ID,
		AttendeeName:  "User B",
		AttendeeEmail: "userb@xhibia.test",
	})
	if err != nil || entryB.Position == nil || *entryB.Position != 1 || entryB.Status != domain.WaitlistStatusWaiting {
		t.Fatalf("unexpected entryB: %+v (%v)", entryB, err)
	}

	// Duplicate join -> ErrAlreadyOnWaitlist.
	if _, err := svc.JoinWaitlist(ctx, userB, service.JoinWaitlistInput{
		TicketTypeID: tier.ID,
		AttendeeName: "User B",
	}); !errors.Is(err, domain.ErrAlreadyOnWaitlist) {
		t.Fatalf("expected ErrAlreadyOnWaitlist, got %v", err)
	}

	// User C joins -> position 2; User D joins -> position 3 and leaves.
	entryC, err := svc.JoinWaitlist(ctx, userC, service.JoinWaitlistInput{
		TicketTypeID: tier.ID,
		AttendeeName: "User C",
	})
	if err != nil || entryC.Position == nil || *entryC.Position != 2 {
		t.Fatalf("unexpected entryC: %+v (%v)", entryC, err)
	}
	entryD, err := svc.JoinWaitlist(ctx, userD, service.JoinWaitlistInput{
		TicketTypeID: tier.ID,
		AttendeeName: "User D",
	})
	if err != nil || entryD.Position == nil || *entryD.Position != 3 {
		t.Fatalf("unexpected entryD: %+v (%v)", entryD, err)
	}
	leftD, err := svc.LeaveWaitlist(ctx, userD, tier.ID)
	if err != nil || leftD.Status != domain.WaitlistStatusCancelled {
		t.Fatalf("expected cancelled waitlist entry for userD, got %+v (%v)", leftD, err)
	}
	if _, err := svc.LeaveWaitlist(ctx, userD, tier.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound leaving twice, got %v", err)
	}

	// Organizer list enforces event scope.
	if _, err := svc.ListEventWaitlist(ctx, otherOrg, eventID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for wrong-event organizer, got %v", err)
	}
	evList, err := svc.ListEventWaitlist(ctx, org, eventID)
	if err != nil || len(evList) != 3 {
		t.Fatalf("expected 3 event waitlist rows, got len=%d err=%v", len(evList), err)
	}

	// User A cancels -> User B (FIFO #1) is promoted to notified & emailed, User C stays waiting at #1!
	if _, err := svc.CancelTicket(ctx, userA, service.CancelTicketInput{TicketID: ticketA.ID}); err != nil {
		t.Fatalf("cancel ticketA: %v", err)
	}

	if pub.countByRoutingKey(service.RoutingKeyWaitlistSpotAvailable) != 1 {
		t.Fatalf("expected 1 waitlist.spot_available event, got %d", pub.countByRoutingKey(service.RoutingKeyWaitlistSpotAvailable))
	}
	rawEv, ok := pub.lastByRoutingKey(service.RoutingKeyWaitlistSpotAvailable)
	if !ok {
		t.Fatalf("missing waitlist.spot_available payload")
	}
	wlEv, ok := rawEv.(domain.WaitlistSpotAvailableEvent)
	if !ok || wlEv.WaitlistEntryID != entryB.ID || wlEv.AttendeeEmail != "userb@xhibia.test" || wlEv.TicketTypeName != "Limited Pass" {
		t.Fatalf("unexpected waitlist.spot_available payload: %+v", rawEv)
	}

	myB, err := svc.ListMyWaitlist(ctx, userB)
	if err != nil || len(myB) != 1 || myB[0].Status != domain.WaitlistStatusNotified || myB[0].NotifiedAt == nil {
		t.Fatalf("expected userB waitlist status=notified, got %+v (%v)", myB, err)
	}
	myC, err := svc.ListMyWaitlist(ctx, userC)
	if err != nil || len(myC) != 1 || myC[0].Status != domain.WaitlistStatusWaiting || myC[0].Position == nil || *myC[0].Position != 1 {
		t.Fatalf("expected userC still waiting at position=1, got %+v (%v)", myC, err)
	}
}

func TestEventSummaryMathChannelsAndExportFilters(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	gw := newStubPaymentGateway()
	pub := &spyPublisher{}
	checkin := newMemoryCheckinStore()
	svc := service.NewTicketingService(store, gw, pub, checkin, "test-secret", nil)

	eventID := uuid.New()
	otherEventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	orgScoped := &auth.Claims{UserID: uuid.New(), Email: "org@xhibia.test", Role: domain.RoleOrganizer, EventID: &eventID}
	otherOrg := &auth.Claims{UserID: uuid.New(), Email: "other@xhibia.test", Role: domain.RoleOrganizer, EventID: &otherEventID}
	visitor := &auth.Claims{UserID: uuid.New(), Email: "visitor@xhibia.test", Role: domain.RoleVisitor}

	paidTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "VIP",
		PriceMinor: 25000,
		Currency:   "TRY",
		Quota:      10,
	})
	if err != nil {
		t.Fatalf("create paid tier: %v", err)
	}
	limitedFreeTier, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Free Workshop",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      1,
	})
	if err != nil {
		t.Fatalf("create free tier: %v", err)
	}

	_, err = svc.CreatePromoCode(ctx, admin, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          "SUM20",
		DiscountType:  "percentage",
		DiscountValue: 20,
	})
	if err != nil {
		t.Fatalf("create promo: %v", err)
	}

	// 1) Paid online ticket with 20% promo -> 20000 net, 5000 discount, checked in
	code := "SUM20"
	p1, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Online Buyer",
		AttendeeEmail:  "online@xhibia.test",
		PromoCode:      &code,
		IdempotencyKey: "sum-paid-1",
	})
	if err != nil || p1.PaymentID == nil {
		t.Fatalf("purchase p1: %v", err)
	}
	gw.setStatus(*p1.PaymentID, paymentv1.PaymentStatus_PAID)
	t1, err := svc.FinalizeTicket(ctx, visitor, p1.ID)
	if err != nil || t1.QRToken == nil {
		t.Fatalf("finalize p1: %v", err)
	}
	if _, err := svc.ScanCheckIn(ctx, admin, service.CheckinScanInput{QRToken: *t1.QRToken, EventID: eventID}); err != nil {
		t.Fatalf("checkin t1: %v", err)
	}

	// 2) Paid online ticket later cancelled -> excluded from active & net revenue, counted in total_cancelled
	p2, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Cancelled Buyer",
		AttendeeEmail:  "cancelled@xhibia.test",
		IdempotencyKey: "sum-paid-2",
	})
	if err != nil || p2.PaymentID == nil {
		t.Fatalf("purchase p2: %v", err)
	}
	gw.setStatus(*p2.PaymentID, paymentv1.PaymentStatus_PAID)
	t2, err := svc.FinalizeTicket(ctx, visitor, p2.ID)
	if err != nil {
		t.Fatalf("finalize p2: %v", err)
	}
	if _, err := svc.CancelTicket(ctx, visitor, service.CancelTicketInput{TicketID: t2.ID}); err != nil {
		t.Fatalf("cancel t2: %v", err)
	}

	// 3) Walk-in cash ticket on VIP -> 25000 net, checked in
	markIn := true
	if _, err := svc.CreateWalkInTicket(ctx, admin, service.CreateWalkInTicketInput{
		EventID:        eventID,
		TicketTypeID:   paidTier.ID,
		AttendeeName:   "Cash Visitor",
		AttendeeEmail:  "cash@xhibia.test",
		PaymentMethod:  "cash",
		MarkCheckedIn:  &markIn,
		IdempotencyKey: "sum-cash-1",
	}); err != nil {
		t.Fatalf("walk-in cash: %v", err)
	}

	// 4) Free ticket (issued, not checked in) + 1 waiting waitlist entry
	if _, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   limitedFreeTier.ID,
		AttendeeName:   "Free Visitor",
		AttendeeEmail:  "free@xhibia.test",
		IdempotencyKey: "sum-free-1",
	}); err != nil {
		t.Fatalf("free ticket: %v", err)
	}
	if _, err := svc.JoinWaitlist(ctx, &auth.Claims{UserID: uuid.New(), Email: "wait@xhibia.test", Role: domain.RoleVisitor}, service.JoinWaitlistInput{
		TicketTypeID: limitedFreeTier.ID,
		AttendeeName: "Waiter",
	}); err != nil {
		t.Fatalf("join waitlist: %v", err)
	}

	// Scope check: wrong-event organizer gets ErrForbidden
	if _, err := svc.GetEventSummary(ctx, otherOrg, eventID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for wrong-event organizer, got %v", err)
	}

	summary, err := svc.GetEventSummary(ctx, orgScoped, eventID)
	if err != nil {
		t.Fatalf("GetEventSummary: %v", err)
	}
	if summary.TotalActiveTickets != 3 || summary.TotalCheckedIn != 2 || summary.TotalCancelled != 1 {
		t.Fatalf("unexpected counts: active=%d checked_in=%d cancelled=%d", summary.TotalActiveTickets, summary.TotalCheckedIn, summary.TotalCancelled)
	}
	if summary.CheckInRate != 66.67 {
		t.Fatalf("expected check_in_rate=66.67, got %.2f", summary.CheckInRate)
	}
	if summary.NetRevenueMinor != 45000 || summary.TotalDiscountMinor != 5000 || summary.GrossRevenueMinor != 50000 {
		t.Fatalf("unexpected revenue math: gross=%d discount=%d net=%d", summary.GrossRevenueMinor, summary.TotalDiscountMinor, summary.NetRevenueMinor)
	}
	if summary.WaitlistWaitingCount != 1 {
		t.Fatalf("expected waitlist_waiting_count=1, got %d", summary.WaitlistWaitingCount)
	}

	// Export filter validation
	if _, err := svc.ExportEventAttendees(ctx, orgScoped, service.ExportEventAttendeesInput{
		EventID: eventID,
		Status:  "bogus",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid status filter, got %v", err)
	}

	cashRows, err := svc.ExportEventAttendees(ctx, orgScoped, service.ExportEventAttendeesInput{
		EventID:        eventID,
		PaymentChannel: "cash",
	})
	if err != nil || len(cashRows) != 1 || cashRows[0].AttendeeEmail != "cash@xhibia.test" {
		t.Fatalf("expected 1 cash export row, got %+v (%v)", cashRows, err)
	}
}

type stubWebhookDispatcher struct {
	mu          sync.Mutex
	allowPriv   bool
	deliveries  int
	lastEvent   string
	lastSecret  string
	lastPayload []byte
}

func (d *stubWebhookDispatcher) AllowPrivateURLs() bool { return d.allowPriv }

func (d *stubWebhookDispatcher) Deliver(_ context.Context, ep domain.WebhookEndpoint, eventType string, rawBody []byte) domain.WebhookDelivery {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.deliveries++
	d.lastEvent = eventType
	d.lastSecret = ep.Secret
	d.lastPayload = append([]byte(nil), rawBody...)
	code := 200
	return domain.WebhookDelivery{
		ID:                uuid.New(),
		WebhookEndpointID: ep.ID,
		EventType:         eventType,
		Status:            domain.WebhookDeliverySucceeded,
		ResponseStatus:    &code,
		AttemptCount:      1,
		DeliveredAt:       time.Now().UTC(),
	}
}

func TestWebhooksLifecycleTestPingAndDispatch(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	disp := &stubWebhookDispatcher{allowPriv: false}
	svc := service.NewTicketingService(store, newStubPaymentGateway(), &spyPublisher{}, newMemoryCheckinStore(), "test-secret", nil).
		WithWebhookDispatcher(disp)

	eventID := uuid.New()
	otherEventID := uuid.New()
	org := &auth.Claims{UserID: uuid.New(), Email: "org@xhibia.test", Role: domain.RoleOrganizer, EventID: &eventID}
	otherOrg := &auth.Claims{UserID: uuid.New(), Email: "other@xhibia.test", Role: domain.RoleOrganizer, EventID: &otherEventID}

	// SSRF guard rejects loopback URL.
	if _, err := svc.CreateWebhookEndpoint(ctx, org, service.CreateWebhookEndpointInput{
		EventID:          eventID,
		URL:              "http://127.0.0.1:9000/hook",
		SubscribedEvents: []string{"ticket.issued"},
	}); !errors.Is(err, domain.ErrInvalidWebhookURL) {
		t.Fatalf("expected ErrInvalidWebhookURL for loopback, got %v", err)
	}

	// Invalid event type rejected.
	if _, err := svc.CreateWebhookEndpoint(ctx, org, service.CreateWebhookEndpointInput{
		EventID:          eventID,
		URL:              "https://hooks.example.com/xhibia",
		SubscribedEvents: []string{"unknown.event"},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for unknown event, got %v", err)
	}

	desc := "CRM sync"
	created, err := svc.CreateWebhookEndpoint(ctx, org, service.CreateWebhookEndpointInput{
		EventID:          eventID,
		URL:              "https://hooks.example.com/xhibia",
		Description:      &desc,
		SubscribedEvents: []string{"ticket.issued", "checkin.recorded", "ticket.issued"},
	})
	if err != nil {
		t.Fatalf("CreateWebhookEndpoint: %v", err)
	}
	if created.Secret == "" || created.SecretMasked != webhook.MaskSecret(created.Secret) {
		t.Fatalf("unexpected created secret/mask: secret=%q masked=%q", created.Secret, created.SecretMasked)
	}
	if len(created.SubscribedEvents) != 2 {
		t.Fatalf("expected deduplicated 2 subscribed events, got %+v", created.SubscribedEvents)
	}

	// Wrong-event organizer cannot list, test, update, or delete.
	if _, err := svc.ListWebhookEndpoints(ctx, otherOrg, eventID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden listing other event webhooks, got %v", err)
	}
	if _, err := svc.SendTestWebhook(ctx, otherOrg, created.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden testing other event webhook, got %v", err)
	}

	// SendTestWebhook delivers webhook.test and records delivery log.
	testDelivery, err := svc.SendTestWebhook(ctx, org, created.ID)
	if err != nil || testDelivery.Status != domain.WebhookDeliverySucceeded || testDelivery.EventType != "webhook.test" {
		t.Fatalf("SendTestWebhook failed: %+v (%v)", testDelivery, err)
	}

	// DispatchWebhookEvent dispatches subscribed ticket.issued but ignores unsubscribed ticket.cancelled.
	if err := svc.DispatchWebhookEvent(ctx, eventID, "ticket.cancelled", []byte(`{"event_id":"`+eventID.String()+`"}`)); err != nil {
		t.Fatalf("dispatch unsubscribed: %v", err)
	}
	if disp.deliveries != 1 {
		t.Fatalf("expected unsubscribed event not delivered, deliveries=%d", disp.deliveries)
	}
	if err := svc.DispatchWebhookEvent(ctx, eventID, "ticket.issued", []byte(`{"event_id":"`+eventID.String()+`"}`)); err != nil {
		t.Fatalf("dispatch subscribed: %v", err)
	}
	if disp.deliveries != 2 || disp.lastEvent != "ticket.issued" {
		t.Fatalf("expected ticket.issued delivered, deliveries=%d lastEvent=%q", disp.deliveries, disp.lastEvent)
	}

	deliveries, err := svc.ListWebhookDeliveries(ctx, org, created.ID, 20)
	if err != nil || len(deliveries) != 2 {
		t.Fatalf("expected 2 delivery logs, got len=%d err=%v", len(deliveries), err)
	}

	// Deactivate & delete.
	if _, err := svc.UpdateWebhookEndpoint(ctx, org, service.UpdateWebhookEndpointInput{
		WebhookID:   created.ID,
		SetIsActive: true,
		IsActive:    false,
	}); err != nil {
		t.Fatalf("UpdateWebhookEndpoint: %v", err)
	}
	if err := svc.DeleteWebhookEndpoint(ctx, org, created.ID); err != nil {
		t.Fatalf("DeleteWebhookEndpoint: %v", err)
	}
}

func TestCheckinSnapshotAndOfflineSyncLifecycle(t *testing.T) {
	ctx := context.Background()
	store := newMemoryTicketStore()
	pub := &spyPublisher{}
	checkin := newMemoryCheckinStore()
	svc := service.NewTicketingService(store, newStubPaymentGateway(), pub, checkin, "test-secret", nil)

	eventID := uuid.New()
	otherEventID := uuid.New()
	admin := &auth.Claims{UserID: uuid.New(), Email: "admin@xhibia.test", Role: domain.RoleSuperAdmin}
	kiosk := &auth.Claims{UserID: uuid.New(), Email: "kiosk@xhibia.test", Role: domain.RoleKiosk, EventID: &eventID}
	otherKiosk := &auth.Claims{UserID: uuid.New(), Email: "kiosk2@xhibia.test", Role: domain.RoleKiosk, EventID: &otherEventID}
	visitor := &auth.Claims{UserID: uuid.New(), Email: "visitor@xhibia.test", Role: domain.RoleVisitor}

	tt, err := svc.CreateTicketType(ctx, admin, service.CreateTicketTypeInput{
		EventID:    eventID,
		Name:       "Expo Pass",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      10,
		Section:    strPtr("Hall A"),
		BadgeLabel: strPtr("Visitor"),
		Perks:      []string{"Wi-Fi"},
	})
	if err != nil {
		t.Fatalf("CreateTicketType: %v", err)
	}

	t1, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "Ada Lovelace",
		AttendeeEmail:  "ada@xhibia.test",
		IdempotencyKey: "snap-1",
	})
	if err != nil {
		t.Fatalf("PurchaseTicket 1: %v", err)
	}
	t2, err := svc.PurchaseTicket(ctx, visitor, service.PurchaseTicketInput{
		EventID:        eventID,
		TicketTypeID:   tt.ID,
		AttendeeName:   "Cancelled Guest",
		AttendeeEmail:  "cancel@xhibia.test",
		IdempotencyKey: "snap-2",
	})
	if err != nil {
		t.Fatalf("PurchaseTicket 2: %v", err)
	}
	if _, err := svc.CancelTicket(ctx, visitor, service.CancelTicketInput{TicketID: t2.ID}); err != nil {
		t.Fatalf("CancelTicket: %v", err)
	}

	// RBAC: visitor & wrong-event kiosk forbidden.
	if _, err := svc.GetCheckinSnapshot(ctx, visitor, eventID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for visitor snapshot, got %v", err)
	}
	if _, err := svc.GetCheckinSnapshot(ctx, otherKiosk, eventID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for wrong-event kiosk snapshot, got %v", err)
	}

	// Snapshot includes only active issued/checked_in tickets (excludes cancelled t2).
	snap, err := svc.GetCheckinSnapshot(ctx, kiosk, eventID)
	if err != nil {
		t.Fatalf("GetCheckinSnapshot: %v", err)
	}
	if snap.Total != 1 || len(snap.Passes) != 1 || snap.Passes[0].TicketID != t1.ID || snap.Passes[0].QRToken != *t1.QRToken {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// Reject batch > 500 records.
	oversized := make([]service.CheckinSyncRecordInput, 501)
	if _, err := svc.SyncOfflineCheckIns(ctx, kiosk, service.CheckinSyncInput{
		EventID:  eventID,
		DeviceID: "kiosk-gate-1",
		Records:  oversized,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for >500 batch, got %v", err)
	}

	// Sync mixed batch: valid issued ticket (with offline timestamp), cancelled ticket, unknown token.
	offlineTS := time.Now().UTC().Add(-15 * time.Minute).Truncate(time.Second)
	syncRes, err := svc.SyncOfflineCheckIns(ctx, kiosk, service.CheckinSyncInput{
		EventID:  eventID,
		DeviceID: "kiosk-gate-1",
		Records: []service.CheckinSyncRecordInput{
			{QRToken: *t1.QRToken, CheckedInAt: offlineTS.Format(time.RFC3339)},
			{QRToken: *t2.QRToken, CheckedInAt: offlineTS.Format(time.RFC3339)},
			{QRToken: "unknown-token", CheckedInAt: "not-a-date"},
		},
	})
	if err != nil {
		t.Fatalf("SyncOfflineCheckIns: %v", err)
	}
	if syncRes.Synced != 1 || syncRes.AlreadyCheckedIn != 0 || syncRes.Rejected != 2 || len(syncRes.Results) != 3 {
		t.Fatalf("unexpected sync summary: %+v", syncRes)
	}
	if syncRes.Results[0].Status != domain.CheckinSyncStatusSynced ||
		syncRes.Results[1].Status != domain.CheckinSyncStatusRejected ||
		syncRes.Results[2].Status != domain.CheckinSyncStatusRejected {
		t.Fatalf("unexpected sync per-record results: %+v", syncRes.Results)
	}

	// Verify Redis marker and persisted offline timestamp.
	doneInRedis, err := checkin.IsCheckedIn(ctx, *t1.QRToken)
	if err != nil || !doneInRedis {
		t.Fatalf("expected redis checkin marker set after sync, done=%v err=%v", doneInRedis, err)
	}
	updatedT1, err := store.GetTicketByID(ctx, t1.ID)
	if err != nil || updatedT1.CheckedInAt == nil || !updatedT1.CheckedInAt.Equal(offlineTS) {
		t.Fatalf("expected offline timestamp %v persisted, got %+v (%v)", offlineTS, updatedT1.CheckedInAt, err)
	}

	// Replay the same record idempotently -> already_checked_in, never fails batch.
	replayRes, err := svc.SyncOfflineCheckIns(ctx, kiosk, service.CheckinSyncInput{
		EventID:  eventID,
		DeviceID: "kiosk-gate-1",
		Records: []service.CheckinSyncRecordInput{
			{QRToken: *t1.QRToken, CheckedInAt: offlineTS.Format(time.RFC3339)},
		},
	})
	if err != nil {
		t.Fatalf("SyncOfflineCheckIns replay: %v", err)
	}
	if replayRes.Synced != 0 || replayRes.AlreadyCheckedIn != 1 || replayRes.Rejected != 0 {
		t.Fatalf("expected idempotent already_checked_in on replay, got %+v", replayRes)
	}
}
