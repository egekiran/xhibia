package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/auth"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/grpcclient"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/metrics"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/pb/paymentv1"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/repository"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/webhook"
	"github.com/google/uuid"
)

const (
	RoutingKeyTicketIssued          = "ticket.issued"
	RoutingKeyTicketCancelled       = "ticket.cancelled"
	RoutingKeyWaitlistSpotAvailable = "waitlist.spot_available"
	RoutingKeyCheckinRecorded       = "checkin.recorded"

	checkinLockTTL = 10 * time.Second
	checkinDoneTTL = 24 * time.Hour

	maxSectionLength         = 100
	maxBadgeLabelLength      = 50
	maxPerksCount            = 10
	maxPerkLength            = 120
	maxAttendeeNameLength    = 255
	maxAttendeeCompanyLength = 150
	maxAttendeeTitleLength      = 120
	maxPromoCodeLength          = 50
	maxCancellationReasonLength = 255
	maxWaitlistNameLength       = 150
	maxWebhookDescriptionLength = 200
	defaultWebhookDeliveryLimit = 20
	maxWebhookDeliveryLimit     = 50
	maxCheckinSyncBatchSize     = 500
	maxDeviceIDLength           = 128
	defaultDeskLimit            = 50
	maxDeskLimit                = 100
)

type TicketStore interface {
	CreateTicketType(ctx context.Context, tt domain.TicketType) (domain.TicketType, error)
	ListActiveTicketTypes(ctx context.Context, eventID uuid.UUID) ([]domain.TicketType, error)
	GetTicketTypeByID(ctx context.Context, eventID, ticketTypeID uuid.UUID) (domain.TicketType, error)
	CreatePromoCode(ctx context.Context, promo domain.PromoCode) (domain.PromoCode, error)
	ListPromoCodes(ctx context.Context, eventID uuid.UUID) ([]domain.PromoCode, error)
	GetPromoCodeByID(ctx context.Context, promoCodeID uuid.UUID) (domain.PromoCode, error)
	GetPromoCodeByEventAndCode(ctx context.Context, eventID uuid.UUID, code string) (domain.PromoCode, error)
	UpdatePromoCode(ctx context.Context, params repository.UpdatePromoCodeParams) (domain.PromoCode, error)
	SetEventCapacity(ctx context.Context, eventID uuid.UUID, maxCapacity *int) (domain.EventCapacity, error)
	GetEventCapacity(ctx context.Context, eventID uuid.UUID) (domain.EventCapacity, error)
	ReserveAndCreateTicket(ctx context.Context, params repository.ReserveTicketParams) (repository.ReserveTicketResult, error)
	SetPaymentID(ctx context.Context, ticketID, paymentID uuid.UUID) (domain.Ticket, error)
	GetTicketByID(ctx context.Context, ticketID uuid.UUID) (domain.Ticket, error)
	ListUserTickets(ctx context.Context, userID uuid.UUID) ([]domain.Ticket, error)
	MarkTicketIssued(ctx context.Context, ticketID uuid.UUID, generateQR func(ticketID, eventID uuid.UUID) (string, error)) (domain.Ticket, bool, error)
	CancelTicketAndReleaseQuota(ctx context.Context, ticketID uuid.UUID) (domain.Ticket, error)
	CancelIssuedTicket(ctx context.Context, params repository.CancelIssuedTicketParams) (domain.Ticket, error)
	CheckInByQRToken(ctx context.Context, qrToken string, eventID uuid.UUID) (domain.CheckinBadge, error)
	CheckInByQRTokenAt(ctx context.Context, qrToken string, eventID uuid.UUID, checkedInAt *time.Time) (domain.CheckinBadge, error)
	ListCheckinSnapshot(ctx context.Context, eventID uuid.UUID) ([]domain.CheckinSnapshotPass, error)
	ListDeskAttendees(ctx context.Context, params repository.ListDeskAttendeesParams) ([]domain.DeskAttendee, error)
	UpdateDeskAttendee(ctx context.Context, params repository.UpdateDeskAttendeeParams) (domain.Ticket, error)
	GetOrPrintDeskBadge(ctx context.Context, ticketID uuid.UUID, markCheckedIn bool) (domain.DeskBadge, bool, error)
	CreateWalkInTicket(ctx context.Context, params repository.CreateWalkInTicketParams) (repository.CreateWalkInTicketResult, error)
	IssueExhibitorPass(ctx context.Context, params repository.IssueExhibitorPassParams) (repository.IssueExhibitorPassResult, error)
	JoinWaitlist(ctx context.Context, params repository.JoinWaitlistParams) (domain.WaitlistEntry, error)
	LeaveWaitlist(ctx context.Context, ticketTypeID, userID uuid.UUID) (domain.WaitlistEntry, error)
	ListMyWaitlist(ctx context.Context, userID uuid.UUID) ([]domain.WaitlistEntry, error)
	ListEventWaitlist(ctx context.Context, eventID uuid.UUID) ([]domain.WaitlistEntry, error)
	ClaimNextWaitlistEntry(ctx context.Context, ticketTypeID uuid.UUID) (*domain.WaitlistEntry, error)
	GetEventSummary(ctx context.Context, eventID uuid.UUID) (domain.EventSummaryReport, error)
	ListEventAttendeesForExport(ctx context.Context, params repository.ExportEventAttendeesParams) ([]domain.AttendeeExportRow, error)
	CreateWebhookEndpoint(ctx context.Context, ep domain.WebhookEndpoint) (domain.WebhookEndpoint, error)
	ListWebhookEndpoints(ctx context.Context, eventID uuid.UUID) ([]domain.WebhookEndpoint, error)
	GetWebhookEndpointByID(ctx context.Context, webhookID uuid.UUID) (domain.WebhookEndpoint, error)
	UpdateWebhookEndpoint(ctx context.Context, params repository.UpdateWebhookEndpointParams) (domain.WebhookEndpoint, error)
	DeleteWebhookEndpoint(ctx context.Context, webhookID uuid.UUID) error
	ListActiveWebhooksForEventType(ctx context.Context, eventID uuid.UUID, eventType string) ([]domain.WebhookEndpoint, error)
	RecordWebhookDelivery(ctx context.Context, delivery domain.WebhookDelivery) (domain.WebhookDelivery, error)
	ListWebhookDeliveries(ctx context.Context, webhookID uuid.UUID, limit int) ([]domain.WebhookDelivery, error)
}

type WebhookDispatcher interface {
	AllowPrivateURLs() bool
	Deliver(ctx context.Context, endpoint domain.WebhookEndpoint, eventType string, rawBody []byte) domain.WebhookDelivery
}

type PaymentGateway interface {
	CreatePaymentIntent(ctx context.Context, input grpcclient.PaymentIntentInput) (grpcclient.PaymentResult, error)
	GetPaymentStatus(ctx context.Context, paymentID uuid.UUID) (grpcclient.PaymentResult, error)
	RefundPayment(ctx context.Context, input grpcclient.RefundPaymentInput) (grpcclient.RefundPaymentResult, error)
}

type EventPublisher interface {
	Publish(ctx context.Context, routingKey string, payload any) error
}

type CheckinStore interface {
	IsCheckedIn(ctx context.Context, qrToken string) (bool, error)
	AcquireScanLock(ctx context.Context, qrToken string, ttl time.Duration) (bool, error)
	ReleaseScanLock(ctx context.Context, qrToken string) error
	MarkCheckedIn(ctx context.Context, qrToken string, ttl time.Duration) error
	ClearCheckIn(ctx context.Context, qrToken string) error
}

type MetricsRecorder interface {
	RecordTicketIssued(ticketType string)
	RecordCheckinScan(result string)
}

type noopMetricsRecorder struct{}

func (noopMetricsRecorder) RecordTicketIssued(string) {}
func (noopMetricsRecorder) RecordCheckinScan(string)  {}

type CreateTicketTypeInput struct {
	EventID       uuid.UUID
	Name          string
	PriceMinor    int64
	Currency      string
	Quota         int
	IsActive      *bool
	Section       *string
	Perks         []string
	BadgeLabel    *string
	SalesStartsAt *time.Time
	SalesEndsAt   *time.Time
	MaxPerUser    *int
}

type PurchaseTicketInput struct {
	EventID         uuid.UUID
	TicketTypeID    uuid.UUID
	AttendeeName    string
	AttendeeEmail   string
	AttendeeCompany *string
	AttendeeTitle   *string
	PromoCode       *string
	IdempotencyKey  string
}

type CreatePromoCodeInput struct {
	EventID       uuid.UUID
	Code          string
	DiscountType  string
	DiscountValue int
	MaxUses       *int
	ExpiresAt     *time.Time
	IsActive      *bool
}

type UpdatePromoCodeInput struct {
	PromoCodeID  uuid.UUID
	SetIsActive  bool
	IsActive     bool
	SetMaxUses   bool
	MaxUses      *int
	SetExpiresAt bool
	ExpiresAt    *time.Time
}

type ValidatePromoCodeInput struct {
	EventID      uuid.UUID
	TicketTypeID uuid.UUID
	Code         string
}

type ListDeskAttendeesInput struct {
	EventID uuid.UUID
	Query   string
	Status  string
	Limit   int
}

type UpdateDeskAttendeeInput struct {
	TicketID        uuid.UUID
	SetName         bool
	AttendeeName    string
	SetCompany      bool
	AttendeeCompany *string
	SetTitle        bool
	AttendeeTitle   *string
}

type PrintDeskBadgeInput struct {
	TicketID      uuid.UUID
	MarkCheckedIn bool
}

type CreateWalkInTicketInput struct {
	EventID         uuid.UUID
	TicketTypeID    uuid.UUID
	AttendeeName    string
	AttendeeEmail   string
	AttendeeCompany *string
	AttendeeTitle   *string
	PaymentMethod   string
	MarkCheckedIn   *bool
	IdempotencyKey  string
}

type CheckinScanInput struct {
	QRToken string
	EventID uuid.UUID
}

type CancelTicketInput struct {
	TicketID uuid.UUID
	Reason   *string
}

type JoinWaitlistInput struct {
	TicketTypeID  uuid.UUID
	AttendeeName  string
	AttendeeEmail string
}

type ExportEventAttendeesInput struct {
	EventID        uuid.UUID
	Status         string
	TicketTypeID   *uuid.UUID
	PaymentChannel string
	Query          string
}

type CreateWebhookEndpointInput struct {
	EventID          uuid.UUID
	URL              string
	Description      *string
	SubscribedEvents []string
	IsActive         *bool
}

type UpdateWebhookEndpointInput struct {
	WebhookID           uuid.UUID
	SetURL              bool
	URL                 string
	SetDescription      bool
	Description         *string
	SetSubscribedEvents bool
	SubscribedEvents    []string
	SetIsActive         bool
	IsActive            bool
}

type TicketingService struct {
	repo              TicketStore
	payments          PaymentGateway
	publisher         EventPublisher
	checkinStore      CheckinStore
	webhookDispatcher WebhookDispatcher
	metrics           MetricsRecorder
	qrSigningSecret   []byte
	logger            *slog.Logger
}

func NewTicketingService(
	repo TicketStore,
	payments PaymentGateway,
	publisher EventPublisher,
	checkinStore CheckinStore,
	qrSigningSecret string,
	logger *slog.Logger,
) *TicketingService {
	if logger == nil {
		logger = slog.Default()
	}
	return &TicketingService{
		repo:              repo,
		payments:          payments,
		publisher:         publisher,
		checkinStore:      checkinStore,
		webhookDispatcher: webhook.NewDispatcher(false, webhook.DefaultTimeout),
		metrics:           noopMetricsRecorder{},
		qrSigningSecret:   []byte(qrSigningSecret),
		logger:            logger,
	}
}

func (s *TicketingService) WithMetrics(recorder MetricsRecorder) *TicketingService {
	if recorder != nil {
		s.metrics = recorder
	}
	return s
}

func (s *TicketingService) WithWebhookDispatcher(dispatcher WebhookDispatcher) *TicketingService {
	if dispatcher != nil {
		s.webhookDispatcher = dispatcher
	}
	return s
}

func (s *TicketingService) CreateTicketType(ctx context.Context, claims *auth.Claims, input CreateTicketTypeInput) (domain.TicketType, error) {
	if claims.Role == domain.RoleOrganizer && claims.EventID != nil && *claims.EventID != input.EventID {
		return domain.TicketType{}, domain.ErrForbidden
	}

	name := strings.TrimSpace(input.Name)
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if input.EventID == uuid.Nil || name == "" || input.PriceMinor < 0 || len(currency) != 3 || input.Quota <= 0 {
		return domain.TicketType{}, domain.ErrInvalidInput
	}

	isActive := true
	if input.IsActive != nil {
		isActive = *input.IsActive
	}

	section, err := normalizeOptionalString(input.Section, maxSectionLength)
	if err != nil {
		return domain.TicketType{}, err
	}

	badgeLabel, err := normalizeOptionalString(input.BadgeLabel, maxBadgeLabelLength)
	if err != nil {
		return domain.TicketType{}, err
	}

	perks, err := normalizePerks(input.Perks)
	if err != nil {
		return domain.TicketType{}, err
	}

	if input.SalesStartsAt != nil && input.SalesEndsAt != nil && !input.SalesEndsAt.After(*input.SalesStartsAt) {
		return domain.TicketType{}, domain.ErrInvalidInput
	}

	if input.MaxPerUser != nil && *input.MaxPerUser < 1 {
		return domain.TicketType{}, domain.ErrInvalidInput
	}

	return s.repo.CreateTicketType(ctx, domain.TicketType{
		ID:            uuid.New(),
		EventID:       input.EventID,
		Name:          name,
		PriceMinor:    input.PriceMinor,
		Currency:      currency,
		Quota:         input.Quota,
		IsActive:      isActive,
		Section:       section,
		Perks:         perks,
		BadgeLabel:    badgeLabel,
		SalesStartsAt: input.SalesStartsAt,
		SalesEndsAt:   input.SalesEndsAt,
		MaxPerUser:    input.MaxPerUser,
	})
}

func (s *TicketingService) ListActiveTicketTypes(ctx context.Context, eventID uuid.UUID) ([]domain.TicketType, error) {
	if eventID == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	return s.repo.ListActiveTicketTypes(ctx, eventID)
}

func (s *TicketingService) SetEventCapacity(ctx context.Context, claims *auth.Claims, eventID uuid.UUID, maxCapacity *int) (domain.EventCapacity, error) {
	if eventID == uuid.Nil {
		return domain.EventCapacity{}, domain.ErrInvalidInput
	}
	if claims.Role == domain.RoleOrganizer && claims.EventID != nil && *claims.EventID != eventID {
		return domain.EventCapacity{}, domain.ErrForbidden
	}
	if maxCapacity != nil && *maxCapacity < 1 {
		return domain.EventCapacity{}, domain.ErrInvalidInput
	}
	return s.repo.SetEventCapacity(ctx, eventID, maxCapacity)
}

func (s *TicketingService) GetEventCapacity(ctx context.Context, eventID uuid.UUID) (domain.EventCapacity, error) {
	if eventID == uuid.Nil {
		return domain.EventCapacity{}, domain.ErrInvalidInput
	}
	return s.repo.GetEventCapacity(ctx, eventID)
}

func (s *TicketingService) CreatePromoCode(ctx context.Context, claims *auth.Claims, input CreatePromoCodeInput) (domain.PromoCode, error) {
	if input.EventID == uuid.Nil {
		return domain.PromoCode{}, domain.ErrInvalidInput
	}
	if claims.Role == domain.RoleOrganizer && claims.EventID != nil && *claims.EventID != input.EventID {
		return domain.PromoCode{}, domain.ErrForbidden
	}

	code := strings.ToUpper(strings.TrimSpace(input.Code))
	if code == "" || utf8.RuneCountInString(code) > maxPromoCodeLength {
		return domain.PromoCode{}, domain.ErrInvalidInput
	}

	var discountType domain.DiscountType
	switch strings.ToLower(strings.TrimSpace(input.DiscountType)) {
	case string(domain.DiscountTypePercentage):
		discountType = domain.DiscountTypePercentage
		if input.DiscountValue < 1 || input.DiscountValue > 100 {
			return domain.PromoCode{}, domain.ErrInvalidInput
		}
	case string(domain.DiscountTypeFixed):
		discountType = domain.DiscountTypeFixed
		if input.DiscountValue <= 0 {
			return domain.PromoCode{}, domain.ErrInvalidInput
		}
	default:
		return domain.PromoCode{}, domain.ErrInvalidInput
	}

	if input.MaxUses != nil && *input.MaxUses < 1 {
		return domain.PromoCode{}, domain.ErrInvalidInput
	}

	isActive := true
	if input.IsActive != nil {
		isActive = *input.IsActive
	}

	return s.repo.CreatePromoCode(ctx, domain.PromoCode{
		ID:            uuid.New(),
		EventID:       input.EventID,
		Code:          code,
		DiscountType:  discountType,
		DiscountValue: input.DiscountValue,
		MaxUses:       input.MaxUses,
		ExpiresAt:     input.ExpiresAt,
		IsActive:      isActive,
	})
}

func (s *TicketingService) ListPromoCodes(ctx context.Context, claims *auth.Claims, eventID uuid.UUID) ([]domain.PromoCode, error) {
	if eventID == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	if claims.Role == domain.RoleOrganizer && claims.EventID != nil && *claims.EventID != eventID {
		return nil, domain.ErrForbidden
	}
	return s.repo.ListPromoCodes(ctx, eventID)
}

func (s *TicketingService) UpdatePromoCode(ctx context.Context, claims *auth.Claims, input UpdatePromoCodeInput) (domain.PromoCode, error) {
	if input.PromoCodeID == uuid.Nil {
		return domain.PromoCode{}, domain.ErrInvalidInput
	}
	existing, err := s.repo.GetPromoCodeByID(ctx, input.PromoCodeID)
	if err != nil {
		return domain.PromoCode{}, err
	}
	if claims.Role == domain.RoleOrganizer && claims.EventID != nil && *claims.EventID != existing.EventID {
		return domain.PromoCode{}, domain.ErrForbidden
	}
	if input.SetMaxUses && input.MaxUses != nil && *input.MaxUses < 1 {
		return domain.PromoCode{}, domain.ErrInvalidInput
	}

	return s.repo.UpdatePromoCode(ctx, repository.UpdatePromoCodeParams{
		ID:           input.PromoCodeID,
		SetIsActive:  input.SetIsActive,
		IsActive:     input.IsActive,
		SetMaxUses:   input.SetMaxUses,
		MaxUses:      input.MaxUses,
		SetExpiresAt: input.SetExpiresAt,
		ExpiresAt:    input.ExpiresAt,
	})
}

func (s *TicketingService) ValidatePromoCode(ctx context.Context, input ValidatePromoCodeInput) (domain.PromoValidationResult, error) {
	code := strings.ToUpper(strings.TrimSpace(input.Code))
	if input.EventID == uuid.Nil || input.TicketTypeID == uuid.Nil || code == "" || utf8.RuneCountInString(code) > maxPromoCodeLength {
		return domain.PromoValidationResult{}, domain.ErrInvalidInput
	}

	tt, err := s.repo.GetTicketTypeByID(ctx, input.EventID, input.TicketTypeID)
	if err != nil {
		return domain.PromoValidationResult{}, err
	}
	if !tt.IsActive {
		return domain.PromoValidationResult{}, domain.ErrTicketInactive
	}

	promo, err := s.repo.GetPromoCodeByEventAndCode(ctx, input.EventID, code)
	if err != nil {
		return domain.PromoValidationResult{}, err
	}
	if !promo.IsActive {
		return domain.PromoValidationResult{}, domain.ErrPromoInactive
	}
	now := time.Now().UTC()
	if promo.ExpiresAt != nil && now.After(*promo.ExpiresAt) {
		return domain.PromoValidationResult{}, domain.ErrPromoExpired
	}
	if promo.MaxUses != nil && promo.UsedCount >= *promo.MaxUses {
		return domain.PromoValidationResult{}, domain.ErrPromoQuotaExceeded
	}

	discountMinor, finalPriceMinor := domain.ComputeDiscount(tt.PriceMinor, promo.DiscountType, promo.DiscountValue)
	return domain.PromoValidationResult{
		Code:               promo.Code,
		DiscountType:       promo.DiscountType,
		DiscountValue:      promo.DiscountValue,
		OriginalPriceMinor: tt.PriceMinor,
		DiscountMinor:      discountMinor,
		FinalPriceMinor:    finalPriceMinor,
	}, nil
}

func (s *TicketingService) PurchaseTicket(ctx context.Context, claims *auth.Claims, input PurchaseTicketInput) (domain.Ticket, error) {
	name := strings.TrimSpace(input.AttendeeName)
	email := strings.ToLower(strings.TrimSpace(input.AttendeeEmail))
	idemKey := strings.TrimSpace(input.IdempotencyKey)

	if input.EventID == uuid.Nil || input.TicketTypeID == uuid.Nil || name == "" || !strings.Contains(email, "@") || idemKey == "" {
		return domain.Ticket{}, domain.ErrInvalidInput
	}

	company, err := normalizeOptionalString(input.AttendeeCompany, maxAttendeeCompanyLength)
	if err != nil {
		return domain.Ticket{}, err
	}
	title, err := normalizeOptionalString(input.AttendeeTitle, maxAttendeeTitleLength)
	if err != nil {
		return domain.Ticket{}, err
	}

	var promoCode string
	if input.PromoCode != nil {
		promoCode = strings.ToUpper(strings.TrimSpace(*input.PromoCode))
		if utf8.RuneCountInString(promoCode) > maxPromoCodeLength {
			return domain.Ticket{}, domain.ErrInvalidInput
		}
	}

	reserved, err := s.repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
		EventID:         input.EventID,
		TicketTypeID:    input.TicketTypeID,
		UserID:          claims.UserID,
		IdempotencyKey:  idemKey,
		AttendeeName:    name,
		AttendeeEmail:   email,
		AttendeeCompany: company,
		AttendeeTitle:   title,
		PromoCode:       promoCode,
		GenerateQR:      s.generateQRToken,
	})
	if err != nil {
		return domain.Ticket{}, err
	}

	if reserved.AlreadyExists {
		return reserved.Ticket, nil
	}

	// Free ticket (or 100% discounted): already atomically issued with QR token -> skip payment gRPC.
	if reserved.FinalPriceMinor == 0 {
		s.metrics.RecordTicketIssued(metrics.TicketTypeFree)
		s.publishTicketIssued(ctx, reserved.Ticket)
		return reserved.Ticket, nil
	}

	// Paid ticket: create payment intent over gRPC outside the PostgreSQL row lock.
	paymentRes, err := s.payments.CreatePaymentIntent(ctx, grpcclient.PaymentIntentInput{
		IdempotencyKey: idemKey,
		EventID:        reserved.Ticket.EventID,
		OrderID:        reserved.Ticket.ID,
		UserID:         claims.UserID,
		AmountMinor:    reserved.FinalPriceMinor,
		Currency:       reserved.TicketType.Currency,
	})
	if err != nil {
		// Compensating transaction: cancel reserved ticket and restore quota so no inventory leaks.
		if _, cancelErr := s.repo.CancelTicketAndReleaseQuota(ctx, reserved.Ticket.ID); cancelErr != nil {
			s.logger.Error("failed compensating quota release after payment gRPC error",
				"ticket_id", reserved.Ticket.ID,
				"grpc_error", err,
				"cancel_error", cancelErr,
			)
		}
		return domain.Ticket{}, fmt.Errorf("%w: %v", domain.ErrPaymentUpstream, err)
	}

	updated, err := s.repo.SetPaymentID(ctx, reserved.Ticket.ID, paymentRes.PaymentID)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("persist payment_id on ticket: %w", err)
	}
	return updated, nil
}

func (s *TicketingService) FinalizeTicket(ctx context.Context, claims *auth.Claims, ticketID uuid.UUID) (domain.Ticket, error) {
	if ticketID == uuid.Nil {
		return domain.Ticket{}, domain.ErrInvalidInput
	}

	ticket, err := s.repo.GetTicketByID(ctx, ticketID)
	if err != nil {
		return domain.Ticket{}, err
	}

	if !canManageTicket(ticket, claims) {
		return domain.Ticket{}, domain.ErrForbidden
	}

	if ticket.Status == domain.TicketStatusIssued {
		return ticket, nil
	}
	if ticket.Status != domain.TicketStatusPendingPayment {
		return domain.Ticket{}, domain.ErrInvalidState
	}
	if ticket.PaymentID == nil {
		return domain.Ticket{}, domain.ErrInvalidState
	}

	paymentRes, err := s.payments.GetPaymentStatus(ctx, *ticket.PaymentID)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("%w: %v", domain.ErrPaymentUpstream, err)
	}

	switch paymentRes.Status {
	case paymentv1.PaymentStatus_PAID:
		issued, transitioned, issueErr := s.repo.MarkTicketIssued(ctx, ticket.ID, s.generateQRToken)
		if issueErr != nil {
			return domain.Ticket{}, issueErr
		}
		if transitioned {
			s.metrics.RecordTicketIssued(metrics.TicketTypePaid)
			s.publishTicketIssued(ctx, issued)
		}
		return issued, nil

	case paymentv1.PaymentStatus_FAILED, paymentv1.PaymentStatus_REFUNDED:
		return s.repo.CancelTicketAndReleaseQuota(ctx, ticket.ID)

	case paymentv1.PaymentStatus_PENDING:
		return domain.Ticket{}, domain.ErrPaymentPending

	default:
		return domain.Ticket{}, domain.ErrPaymentUpstream
	}
}

func (s *TicketingService) ListMyTickets(ctx context.Context, claims *auth.Claims) ([]domain.Ticket, error) {
	return s.repo.ListUserTickets(ctx, claims.UserID)
}

func (s *TicketingService) CancelTicket(ctx context.Context, claims *auth.Claims, input CancelTicketInput) (domain.CancelTicketResult, error) {
	if input.TicketID == uuid.Nil {
		return domain.CancelTicketResult{}, domain.ErrInvalidInput
	}

	reason, err := normalizeOptionalString(input.Reason, maxCancellationReasonLength)
	if err != nil {
		return domain.CancelTicketResult{}, err
	}

	ticket, err := s.repo.GetTicketByID(ctx, input.TicketID)
	if err != nil {
		return domain.CancelTicketResult{}, err
	}

	if !canCancelTicket(ticket, claims) {
		return domain.CancelTicketResult{}, domain.ErrForbidden
	}

	switch ticket.Status {
	case domain.TicketStatusCancelled:
		return domain.CancelTicketResult{}, domain.ErrTicketAlreadyCancelled
	case domain.TicketStatusCheckedIn:
		return domain.CancelTicketResult{}, domain.ErrCannotCancelCheckedInTicket
	case domain.TicketStatusIssued:
		// proceed
	default:
		return domain.CancelTicketResult{}, domain.ErrInvalidState
	}

	chargedAmountMinor := ticket.TicketTypePrice
	if ticket.FinalPriceMinor != nil {
		chargedAmountMinor = *ticket.FinalPriceMinor
	}

	var refundID *string
	var refundedAmountMinor int64
	var refundStatus string
	currency := ticket.Currency

	if ticket.PaymentChannel == domain.PaymentChannelOnline && ticket.PaymentID != nil && chargedAmountMinor > 0 {
		reasonText := ""
		if reason != nil {
			reasonText = *reason
		}
		refundRes, refundErr := s.payments.RefundPayment(ctx, grpcclient.RefundPaymentInput{
			TransactionID:  *ticket.PaymentID,
			IdempotencyKey: "refund:" + ticket.ID.String(),
			Reason:         reasonText,
		})
		if refundErr != nil {
			return domain.CancelTicketResult{}, fmt.Errorf("%w: %v", domain.ErrPaymentUpstream, refundErr)
		}
		if refundRes.RefundID != "" {
			rid := refundRes.RefundID
			refundID = &rid
		}
		refundedAmountMinor = refundRes.RefundedAmountMinor
		refundStatus = refundRes.Status
		if refundRes.Currency != "" {
			currency = refundRes.Currency
		}
	}

	updated, err := s.repo.CancelIssuedTicket(ctx, repository.CancelIssuedTicketParams{
		TicketID:          ticket.ID,
		CancelledByUserID: claims.UserID,
		Reason:            reason,
		RefundID:          refundID,
	})
	if err != nil {
		return domain.CancelTicketResult{}, err
	}
	if updated.Currency == "" {
		updated.Currency = currency
	}

	if updated.QRToken != nil && *updated.QRToken != "" {
		if clearErr := s.checkinStore.ClearCheckIn(ctx, *updated.QRToken); clearErr != nil {
			s.logger.Warn("failed to clear redis checkin state for cancelled ticket",
				"ticket_id", updated.ID,
				"error", clearErr,
			)
		}
	}

	cancelledAt := time.Now().UTC()
	if updated.CancelledAt != nil {
		cancelledAt = updated.CancelledAt.UTC()
	}

	s.publishTicketCancelled(ctx, domain.TicketCancelledEvent{
		EventType:           RoutingKeyTicketCancelled,
		TicketID:            updated.ID,
		EventID:             updated.EventID,
		TicketTypeID:        updated.TicketTypeID,
		TicketTypeName:      updated.TicketTypeName,
		AttendeeName:        updated.AttendeeName,
		AttendeeEmail:       updated.AttendeeEmail,
		RefundedAmountMinor: refundedAmountMinor,
		Currency:            updated.Currency,
		RefundID:            updated.RefundID,
		Reason:              updated.CancellationReason,
		CancelledAt:         cancelledAt,
	})

	// Automatically promote and notify the next FIFO waiting user for this tier.
	s.notifyNextWaitlistEntry(ctx, updated.TicketTypeID)

	return domain.CancelTicketResult{
		Ticket:              updated,
		RefundedAmountMinor: refundedAmountMinor,
		RefundStatus:        refundStatus,
	}, nil
}

func (s *TicketingService) JoinWaitlist(ctx context.Context, claims *auth.Claims, input JoinWaitlistInput) (domain.WaitlistEntry, error) {
	if input.TicketTypeID == uuid.Nil {
		return domain.WaitlistEntry{}, domain.ErrInvalidInput
	}

	email := strings.ToLower(strings.TrimSpace(input.AttendeeEmail))
	if email == "" {
		email = strings.ToLower(strings.TrimSpace(claims.Email))
	}
	if !strings.Contains(email, "@") || utf8.RuneCountInString(email) > maxAttendeeNameLength {
		return domain.WaitlistEntry{}, domain.ErrInvalidInput
	}

	name := strings.TrimSpace(input.AttendeeName)
	if name == "" {
		if localPart, _, found := strings.Cut(email, "@"); found && strings.TrimSpace(localPart) != "" {
			name = strings.TrimSpace(localPart)
		} else {
			name = "Visitor"
		}
	}
	if utf8.RuneCountInString(name) > maxWaitlistNameLength {
		return domain.WaitlistEntry{}, domain.ErrInvalidInput
	}

	return s.repo.JoinWaitlist(ctx, repository.JoinWaitlistParams{
		TicketTypeID:  input.TicketTypeID,
		UserID:        claims.UserID,
		AttendeeName:  name,
		AttendeeEmail: email,
	})
}

func (s *TicketingService) LeaveWaitlist(ctx context.Context, claims *auth.Claims, ticketTypeID uuid.UUID) (domain.WaitlistEntry, error) {
	if ticketTypeID == uuid.Nil {
		return domain.WaitlistEntry{}, domain.ErrInvalidInput
	}
	return s.repo.LeaveWaitlist(ctx, ticketTypeID, claims.UserID)
}

func (s *TicketingService) ListMyWaitlist(ctx context.Context, claims *auth.Claims) ([]domain.WaitlistEntry, error) {
	return s.repo.ListMyWaitlist(ctx, claims.UserID)
}

func (s *TicketingService) ListEventWaitlist(ctx context.Context, claims *auth.Claims, eventID uuid.UUID) ([]domain.WaitlistEntry, error) {
	if eventID == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	if claims.Role == domain.RoleOrganizer && claims.EventID != nil && *claims.EventID != eventID {
		return nil, domain.ErrForbidden
	}
	return s.repo.ListEventWaitlist(ctx, eventID)
}

func (s *TicketingService) GetEventSummary(ctx context.Context, claims *auth.Claims, eventID uuid.UUID) (domain.EventSummaryReport, error) {
	if eventID == uuid.Nil {
		return domain.EventSummaryReport{}, domain.ErrInvalidInput
	}
	if !canViewEventReports(claims, eventID) {
		return domain.EventSummaryReport{}, domain.ErrForbidden
	}
	return s.repo.GetEventSummary(ctx, eventID)
}

func (s *TicketingService) ExportEventAttendees(ctx context.Context, claims *auth.Claims, input ExportEventAttendeesInput) ([]domain.AttendeeExportRow, error) {
	if input.EventID == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	if !canViewEventReports(claims, input.EventID) {
		return nil, domain.ErrForbidden
	}

	var statusFilter *domain.TicketStatus
	if raw := strings.ToLower(strings.TrimSpace(input.Status)); raw != "" {
		switch raw {
		case string(domain.TicketStatusIssued):
			st := domain.TicketStatusIssued
			statusFilter = &st
		case string(domain.TicketStatusCheckedIn):
			st := domain.TicketStatusCheckedIn
			statusFilter = &st
		case string(domain.TicketStatusCancelled):
			st := domain.TicketStatusCancelled
			statusFilter = &st
		default:
			return nil, domain.ErrInvalidInput
		}
	}

	var channelFilter *domain.PaymentChannel
	if raw := strings.ToLower(strings.TrimSpace(input.PaymentChannel)); raw != "" {
		switch raw {
		case string(domain.PaymentChannelOnline):
			ch := domain.PaymentChannelOnline
			channelFilter = &ch
		case string(domain.PaymentChannelCash):
			ch := domain.PaymentChannelCash
			channelFilter = &ch
		case string(domain.PaymentChannelPOS):
			ch := domain.PaymentChannelPOS
			channelFilter = &ch
		case string(domain.PaymentChannelFree):
			ch := domain.PaymentChannelFree
			channelFilter = &ch
		default:
			return nil, domain.ErrInvalidInput
		}
	}

	return s.repo.ListEventAttendeesForExport(ctx, repository.ExportEventAttendeesParams{
		EventID:        input.EventID,
		Status:         statusFilter,
		TicketTypeID:   input.TicketTypeID,
		PaymentChannel: channelFilter,
		Query:          strings.TrimSpace(input.Query),
	})
}

func canViewEventReports(claims *auth.Claims, eventID uuid.UUID) bool {
	if claims.Role == domain.RoleSuperAdmin {
		return true
	}
	if claims.Role == domain.RoleOrganizer {
		return claims.EventID == nil || *claims.EventID == eventID
	}
	return false
}

func (s *TicketingService) CreateWebhookEndpoint(ctx context.Context, claims *auth.Claims, input CreateWebhookEndpointInput) (domain.WebhookEndpointCreated, error) {
	if input.EventID == uuid.Nil {
		return domain.WebhookEndpointCreated{}, domain.ErrInvalidInput
	}
	if !canViewEventReports(claims, input.EventID) {
		return domain.WebhookEndpointCreated{}, domain.ErrForbidden
	}

	validURL, err := webhook.ValidateTargetURL(input.URL, s.webhookDispatcher.AllowPrivateURLs())
	if err != nil {
		return domain.WebhookEndpointCreated{}, err
	}

	desc, err := normalizeOptionalString(input.Description, maxWebhookDescriptionLength)
	if err != nil {
		return domain.WebhookEndpointCreated{}, err
	}

	subscribed, err := normalizeWebhookEvents(input.SubscribedEvents)
	if err != nil {
		return domain.WebhookEndpointCreated{}, err
	}

	secret, err := webhook.GenerateSecret()
	if err != nil {
		return domain.WebhookEndpointCreated{}, err
	}

	isActive := true
	if input.IsActive != nil {
		isActive = *input.IsActive
	}

	created, err := s.repo.CreateWebhookEndpoint(ctx, domain.WebhookEndpoint{
		ID:               uuid.New(),
		EventID:          input.EventID,
		URL:              validURL,
		Description:      desc,
		Secret:           secret,
		SubscribedEvents: subscribed,
		IsActive:         isActive,
	})
	if err != nil {
		return domain.WebhookEndpointCreated{}, err
	}
	created.SecretMasked = webhook.MaskSecret(created.Secret)

	return domain.WebhookEndpointCreated{
		WebhookEndpoint: created,
		Secret:          created.Secret,
	}, nil
}

func (s *TicketingService) ListWebhookEndpoints(ctx context.Context, claims *auth.Claims, eventID uuid.UUID) ([]domain.WebhookEndpoint, error) {
	if eventID == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	if !canViewEventReports(claims, eventID) {
		return nil, domain.ErrForbidden
	}

	endpoints, err := s.repo.ListWebhookEndpoints(ctx, eventID)
	if err != nil {
		return nil, err
	}
	for i := range endpoints {
		endpoints[i].SecretMasked = webhook.MaskSecret(endpoints[i].Secret)
	}
	return endpoints, nil
}

func (s *TicketingService) UpdateWebhookEndpoint(ctx context.Context, claims *auth.Claims, input UpdateWebhookEndpointInput) (domain.WebhookEndpoint, error) {
	if input.WebhookID == uuid.Nil {
		return domain.WebhookEndpoint{}, domain.ErrInvalidInput
	}
	existing, err := s.repo.GetWebhookEndpointByID(ctx, input.WebhookID)
	if err != nil {
		return domain.WebhookEndpoint{}, err
	}
	if !canViewEventReports(claims, existing.EventID) {
		return domain.WebhookEndpoint{}, domain.ErrForbidden
	}

	params := repository.UpdateWebhookEndpointParams{
		ID:          input.WebhookID,
		SetIsActive: input.SetIsActive,
		IsActive:    input.IsActive,
	}

	if input.SetURL {
		validURL, urlErr := webhook.ValidateTargetURL(input.URL, s.webhookDispatcher.AllowPrivateURLs())
		if urlErr != nil {
			return domain.WebhookEndpoint{}, urlErr
		}
		params.SetURL = true
		params.URL = validURL
	}
	if input.SetDescription {
		desc, descErr := normalizeOptionalString(input.Description, maxWebhookDescriptionLength)
		if descErr != nil {
			return domain.WebhookEndpoint{}, descErr
		}
		params.SetDescription = true
		params.Description = desc
	}
	if input.SetSubscribedEvents {
		subscribed, evErr := normalizeWebhookEvents(input.SubscribedEvents)
		if evErr != nil {
			return domain.WebhookEndpoint{}, evErr
		}
		params.SetSubscribedEvents = true
		params.SubscribedEvents = subscribed
	}

	updated, err := s.repo.UpdateWebhookEndpoint(ctx, params)
	if err != nil {
		return domain.WebhookEndpoint{}, err
	}
	updated.SecretMasked = webhook.MaskSecret(updated.Secret)
	return updated, nil
}

func (s *TicketingService) DeleteWebhookEndpoint(ctx context.Context, claims *auth.Claims, webhookID uuid.UUID) error {
	if webhookID == uuid.Nil {
		return domain.ErrInvalidInput
	}
	existing, err := s.repo.GetWebhookEndpointByID(ctx, webhookID)
	if err != nil {
		return err
	}
	if !canViewEventReports(claims, existing.EventID) {
		return domain.ErrForbidden
	}
	return s.repo.DeleteWebhookEndpoint(ctx, webhookID)
}

func (s *TicketingService) ListWebhookDeliveries(ctx context.Context, claims *auth.Claims, webhookID uuid.UUID, limit int) ([]domain.WebhookDelivery, error) {
	if webhookID == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	existing, err := s.repo.GetWebhookEndpointByID(ctx, webhookID)
	if err != nil {
		return nil, err
	}
	if !canViewEventReports(claims, existing.EventID) {
		return nil, domain.ErrForbidden
	}
	if limit <= 0 {
		limit = defaultWebhookDeliveryLimit
	}
	if limit > maxWebhookDeliveryLimit {
		limit = maxWebhookDeliveryLimit
	}
	return s.repo.ListWebhookDeliveries(ctx, webhookID, limit)
}

func (s *TicketingService) SendTestWebhook(ctx context.Context, claims *auth.Claims, webhookID uuid.UUID) (domain.WebhookDelivery, error) {
	if webhookID == uuid.Nil {
		return domain.WebhookDelivery{}, domain.ErrInvalidInput
	}
	endpoint, err := s.repo.GetWebhookEndpointByID(ctx, webhookID)
	if err != nil {
		return domain.WebhookDelivery{}, err
	}
	if !canViewEventReports(claims, endpoint.EventID) {
		return domain.WebhookDelivery{}, domain.ErrForbidden
	}

	testPayload := map[string]any{
		"event_type":          "webhook.test",
		"event_id":            endpoint.EventID,
		"webhook_endpoint_id": endpoint.ID,
		"message":             "Test webhook delivery from Xhibia.",
		"sent_at":             time.Now().UTC().Format(time.RFC3339),
	}
	rawBody, err := json.Marshal(testPayload)
	if err != nil {
		return domain.WebhookDelivery{}, fmt.Errorf("marshal webhook.test payload: %w", err)
	}

	delivery := s.webhookDispatcher.Deliver(ctx, endpoint, "webhook.test", rawBody)
	saved, recordErr := s.repo.RecordWebhookDelivery(ctx, delivery)
	if recordErr != nil {
		s.logger.Error("failed to record test webhook delivery", "webhook_id", endpoint.ID, "error", recordErr)
		return delivery, nil
	}
	return saved, nil
}

// DispatchWebhookEvent delivers a domain event payload to all active subscribed endpoints for the event.
func (s *TicketingService) DispatchWebhookEvent(ctx context.Context, eventID uuid.UUID, eventType string, rawBody []byte) error {
	endpoints, err := s.repo.ListActiveWebhooksForEventType(ctx, eventID, eventType)
	if err != nil {
		return fmt.Errorf("load active webhooks for event %s (%s): %w", eventID, eventType, err)
	}
	for _, ep := range endpoints {
		delivery := s.webhookDispatcher.Deliver(ctx, ep, eventType, rawBody)
		if _, recordErr := s.repo.RecordWebhookDelivery(ctx, delivery); recordErr != nil {
			s.logger.Error("failed to persist webhook delivery log",
				"webhook_id", ep.ID,
				"event_type", eventType,
				"status", delivery.Status,
				"error", recordErr,
			)
		}
	}
	return nil
}

func normalizeWebhookEvents(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, domain.ErrInvalidInput
	}
	allowed := map[string]bool{
		RoutingKeyTicketIssued:    true,
		RoutingKeyTicketCancelled: true,
		RoutingKeyCheckinRecorded: true,
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		ev := strings.ToLower(strings.TrimSpace(item))
		if !allowed[ev] {
			return nil, domain.ErrInvalidInput
		}
		if !seen[ev] {
			seen[ev] = true
			out = append(out, ev)
		}
	}
	if len(out) == 0 {
		return nil, domain.ErrInvalidInput
	}
	return out, nil
}

func (s *TicketingService) notifyNextWaitlistEntry(ctx context.Context, ticketTypeID uuid.UUID) {
	claimed, err := s.repo.ClaimNextWaitlistEntry(ctx, ticketTypeID)
	if err != nil {
		s.logger.Error("failed to claim next waitlist entry after ticket cancellation",
			"ticket_type_id", ticketTypeID,
			"error", err,
		)
		return
	}
	if claimed == nil {
		return
	}

	event := domain.WaitlistSpotAvailableEvent{
		EventType:       RoutingKeyWaitlistSpotAvailable,
		WaitlistEntryID: claimed.ID,
		EventID:         claimed.EventID,
		TicketTypeID:    claimed.TicketTypeID,
		TicketTypeName:  claimed.TicketTypeName,
		AttendeeName:    claimed.AttendeeName,
		AttendeeEmail:   claimed.AttendeeEmail,
	}
	if pubErr := s.publisher.Publish(ctx, RoutingKeyWaitlistSpotAvailable, event); pubErr != nil {
		s.logger.Error("failed to publish waitlist.spot_available event to RabbitMQ",
			"waitlist_entry_id", claimed.ID,
			"ticket_type_id", claimed.TicketTypeID,
			"error", pubErr,
		)
	}
}

func (s *TicketingService) ScanCheckIn(ctx context.Context, claims *auth.Claims, input CheckinScanInput) (domain.CheckinBadge, error) {
	qrToken := strings.TrimSpace(input.QRToken)
	if qrToken == "" || input.EventID == uuid.Nil {
		s.metrics.RecordCheckinScan(metrics.CheckinResultInvalid)
		return domain.CheckinBadge{}, domain.ErrInvalidInput
	}

	if claims.Role != domain.RoleSuperAdmin && claims.EventID != nil && *claims.EventID != input.EventID {
		s.metrics.RecordCheckinScan(metrics.CheckinResultInvalid)
		return domain.CheckinBadge{}, domain.ErrForbidden
	}

	// Fast-path Redis check to short-circuit already checked-in badges immediately.
	alreadyDone, err := s.checkinStore.IsCheckedIn(ctx, qrToken)
	if err != nil {
		s.logger.Warn("redis IsCheckedIn failed; falling back to PostgreSQL", "error", err)
	} else if alreadyDone {
		s.metrics.RecordCheckinScan(metrics.CheckinResultDuplicate)
		return domain.CheckinBadge{}, domain.ErrAlreadyCheckedIn
	}

	// Redis SETNX lock prevents simultaneous double-scans at high concurrency.
	lockAcquired, err := s.checkinStore.AcquireScanLock(ctx, qrToken, checkinLockTTL)
	if err != nil {
		return domain.CheckinBadge{}, fmt.Errorf("acquire checkin lock: %w", err)
	}
	if !lockAcquired {
		s.metrics.RecordCheckinScan(metrics.CheckinResultDuplicate)
		return domain.CheckinBadge{}, domain.ErrAlreadyCheckedIn
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if relErr := s.checkinStore.ReleaseScanLock(releaseCtx, qrToken); relErr != nil {
			s.logger.Warn("failed to release checkin redis lock", "error", relErr)
		}
	}()

	badge, err := s.repo.CheckInByQRToken(ctx, qrToken, input.EventID)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrAlreadyCheckedIn):
			s.metrics.RecordCheckinScan(metrics.CheckinResultDuplicate)
			if markErr := s.checkinStore.MarkCheckedIn(ctx, qrToken, checkinDoneTTL); markErr != nil {
				s.logger.Warn("failed to backfill checkin done marker in redis", "error", markErr)
			}
		case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrInvalidState):
			s.metrics.RecordCheckinScan(metrics.CheckinResultInvalid)
		}
		return domain.CheckinBadge{}, err
	}

	s.metrics.RecordCheckinScan(metrics.CheckinResultSuccess)

	if markErr := s.checkinStore.MarkCheckedIn(ctx, qrToken, checkinDoneTTL); markErr != nil {
		s.logger.Warn("failed to set checkin done marker in redis", "error", markErr)
	}

	if pubErr := s.publisher.Publish(ctx, RoutingKeyCheckinRecorded, map[string]any{
		"event_type":       RoutingKeyCheckinRecorded,
		"ticket_id":        badge.TicketID,
		"event_id":         badge.EventID,
		"attendee_name":    badge.AttendeeName,
		"attendee_email":   badge.AttendeeEmail,
		"ticket_type_name": badge.TicketTypeName,
		"section":          badge.Section,
		"perks":            badge.Perks,
		"badge_label":      badge.BadgeLabel,
		"checked_in_at":    badge.CheckedInAt,
	}); pubErr != nil {
		s.logger.Error("failed to publish checkin.recorded event", "ticket_id", badge.TicketID, "error", pubErr)
	}

	return badge, nil
}

type CheckinSyncRecordInput struct {
	QRToken     string
	CheckedInAt string
}

type CheckinSyncInput struct {
	EventID  uuid.UUID
	DeviceID string
	Records  []CheckinSyncRecordInput
}

func (s *TicketingService) GetCheckinSnapshot(ctx context.Context, claims *auth.Claims, eventID uuid.UUID) (domain.CheckinSnapshot, error) {
	if eventID == uuid.Nil {
		return domain.CheckinSnapshot{}, domain.ErrInvalidInput
	}
	if !canOperateEventDesk(claims, eventID) {
		return domain.CheckinSnapshot{}, domain.ErrForbidden
	}

	passes, err := s.repo.ListCheckinSnapshot(ctx, eventID)
	if err != nil {
		return domain.CheckinSnapshot{}, err
	}
	if passes == nil {
		passes = []domain.CheckinSnapshotPass{}
	}

	return domain.CheckinSnapshot{
		EventID:  eventID,
		SyncedAt: time.Now().UTC(),
		Total:    len(passes),
		Passes:   passes,
	}, nil
}

func (s *TicketingService) SyncOfflineCheckIns(ctx context.Context, claims *auth.Claims, input CheckinSyncInput) (domain.CheckinSyncResponse, error) {
	if input.EventID == uuid.Nil {
		return domain.CheckinSyncResponse{}, domain.ErrInvalidInput
	}
	if !canOperateEventDesk(claims, input.EventID) {
		return domain.CheckinSyncResponse{}, domain.ErrForbidden
	}
	if len(input.Records) > maxCheckinSyncBatchSize {
		return domain.CheckinSyncResponse{}, domain.ErrInvalidInput
	}

	deviceID := strings.TrimSpace(input.DeviceID)
	if utf8.RuneCountInString(deviceID) > maxDeviceIDLength {
		return domain.CheckinSyncResponse{}, domain.ErrInvalidInput
	}

	response := domain.CheckinSyncResponse{
		Results: make([]domain.CheckinSyncRecordResult, 0, len(input.Records)),
	}

	for _, rec := range input.Records {
		qrToken := strings.TrimSpace(rec.QRToken)
		if qrToken == "" {
			response.Rejected++
			response.Results = append(response.Results, domain.CheckinSyncRecordResult{
				QRToken: qrToken,
				Status:  domain.CheckinSyncStatusRejected,
				Reason:  "empty_qr_token",
			})
			continue
		}

		var parsedCheckedInAt *time.Time
		if rawTS := strings.TrimSpace(rec.CheckedInAt); rawTS != "" {
			if ts, parseErr := time.Parse(time.RFC3339Nano, rawTS); parseErr == nil && !ts.IsZero() {
				utc := ts.UTC()
				parsedCheckedInAt = &utc
			}
		}

		badge, err := s.repo.CheckInByQRTokenAt(ctx, qrToken, input.EventID, parsedCheckedInAt)
		if err != nil {
			switch {
			case errors.Is(err, domain.ErrAlreadyCheckedIn):
				response.AlreadyCheckedIn++
				response.Results = append(response.Results, domain.CheckinSyncRecordResult{
					QRToken: qrToken,
					Status:  domain.CheckinSyncStatusAlreadyCheckedIn,
				})
				if markErr := s.checkinStore.MarkCheckedIn(ctx, qrToken, checkinDoneTTL); markErr != nil {
					s.logger.Warn("failed to backfill redis checkin marker during offline sync", "error", markErr)
				}
			case errors.Is(err, domain.ErrNotFound):
				response.Rejected++
				response.Results = append(response.Results, domain.CheckinSyncRecordResult{
					QRToken: qrToken,
					Status:  domain.CheckinSyncStatusRejected,
					Reason:  "ticket_not_found",
				})
			case errors.Is(err, domain.ErrInvalidState):
				response.Rejected++
				response.Results = append(response.Results, domain.CheckinSyncRecordResult{
					QRToken: qrToken,
					Status:  domain.CheckinSyncStatusRejected,
					Reason:  "ticket_not_valid_for_checkin",
				})
			default:
				return domain.CheckinSyncResponse{}, fmt.Errorf("sync offline checkin record: %w", err)
			}
			continue
		}

		response.Synced++
		response.Results = append(response.Results, domain.CheckinSyncRecordResult{
			QRToken: qrToken,
			Status:  domain.CheckinSyncStatusSynced,
		})

		s.metrics.RecordCheckinScan(metrics.CheckinResultSuccess)

		if markErr := s.checkinStore.MarkCheckedIn(ctx, qrToken, checkinDoneTTL); markErr != nil {
			s.logger.Warn("failed to set redis checkin marker during offline sync", "ticket_id", badge.TicketID, "error", markErr)
		}

		eventPayload := map[string]any{
			"event_type":       RoutingKeyCheckinRecorded,
			"ticket_id":        badge.TicketID,
			"event_id":         badge.EventID,
			"attendee_name":    badge.AttendeeName,
			"attendee_email":   badge.AttendeeEmail,
			"ticket_type_name": badge.TicketTypeName,
			"section":          badge.Section,
			"perks":            badge.Perks,
			"badge_label":      badge.BadgeLabel,
			"checked_in_at":    badge.CheckedInAt,
			"offline_synced":   true,
		}
		if deviceID != "" {
			eventPayload["device_id"] = deviceID
		}
		if pubErr := s.publisher.Publish(ctx, RoutingKeyCheckinRecorded, eventPayload); pubErr != nil {
			s.logger.Error("failed to publish checkin.recorded event during offline sync", "ticket_id", badge.TicketID, "error", pubErr)
		}
	}

	return response, nil
}

func (s *TicketingService) ListDeskAttendees(ctx context.Context, claims *auth.Claims, input ListDeskAttendeesInput) ([]domain.DeskAttendee, error) {
	if input.EventID == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	if !canOperateEventDesk(claims, input.EventID) {
		return nil, domain.ErrForbidden
	}

	var statusFilter *domain.TicketStatus
	if rawStatus := strings.ToLower(strings.TrimSpace(input.Status)); rawStatus != "" {
		switch rawStatus {
		case "valid", string(domain.TicketStatusIssued):
			st := domain.TicketStatusIssued
			statusFilter = &st
		case string(domain.TicketStatusCheckedIn):
			st := domain.TicketStatusCheckedIn
			statusFilter = &st
		case string(domain.TicketStatusCancelled):
			st := domain.TicketStatusCancelled
			statusFilter = &st
		case string(domain.TicketStatusPendingPayment):
			st := domain.TicketStatusPendingPayment
			statusFilter = &st
		default:
			return nil, domain.ErrInvalidInput
		}
	}

	limit := input.Limit
	if limit <= 0 {
		limit = defaultDeskLimit
	}
	if limit > maxDeskLimit {
		limit = maxDeskLimit
	}

	return s.repo.ListDeskAttendees(ctx, repository.ListDeskAttendeesParams{
		EventID: input.EventID,
		Query:   strings.TrimSpace(input.Query),
		Status:  statusFilter,
		Limit:   limit,
	})
}

func (s *TicketingService) UpdateDeskAttendee(ctx context.Context, claims *auth.Claims, input UpdateDeskAttendeeInput) (domain.Ticket, error) {
	if input.TicketID == uuid.Nil {
		return domain.Ticket{}, domain.ErrInvalidInput
	}

	existing, err := s.repo.GetTicketByID(ctx, input.TicketID)
	if err != nil {
		return domain.Ticket{}, err
	}
	if !canOperateEventDesk(claims, existing.EventID) {
		return domain.Ticket{}, domain.ErrForbidden
	}
	if existing.Status == domain.TicketStatusCancelled {
		return domain.Ticket{}, domain.ErrInvalidState
	}

	var nextName *string
	if input.SetName {
		trimmed := strings.TrimSpace(input.AttendeeName)
		if trimmed == "" || utf8.RuneCountInString(trimmed) > maxAttendeeNameLength {
			return domain.Ticket{}, domain.ErrInvalidInput
		}
		nextName = &trimmed
	}

	var nextCompany *string
	if input.SetCompany {
		normalized, normErr := normalizeOptionalString(input.AttendeeCompany, maxAttendeeCompanyLength)
		if normErr != nil {
			return domain.Ticket{}, normErr
		}
		nextCompany = normalized
	}

	var nextTitle *string
	if input.SetTitle {
		normalized, normErr := normalizeOptionalString(input.AttendeeTitle, maxAttendeeTitleLength)
		if normErr != nil {
			return domain.Ticket{}, normErr
		}
		nextTitle = normalized
	}

	return s.repo.UpdateDeskAttendee(ctx, repository.UpdateDeskAttendeeParams{
		TicketID:        input.TicketID,
		AttendeeName:    nextName,
		SetCompany:      input.SetCompany,
		AttendeeCompany: nextCompany,
		SetTitle:        input.SetTitle,
		AttendeeTitle:   nextTitle,
	})
}

func (s *TicketingService) PrintDeskBadge(ctx context.Context, claims *auth.Claims, input PrintDeskBadgeInput) (domain.DeskBadge, error) {
	if input.TicketID == uuid.Nil {
		return domain.DeskBadge{}, domain.ErrInvalidInput
	}

	existing, err := s.repo.GetTicketByID(ctx, input.TicketID)
	if err != nil {
		return domain.DeskBadge{}, err
	}
	if !canOperateEventDesk(claims, existing.EventID) {
		return domain.DeskBadge{}, domain.ErrForbidden
	}

	badge, markedNow, err := s.repo.GetOrPrintDeskBadge(ctx, input.TicketID, input.MarkCheckedIn)
	if err != nil {
		return domain.DeskBadge{}, err
	}

	// Keep Redis check-in marker consistent so subsequent kiosk scans detect duplicate entry.
	if (markedNow || badge.Reprint) && badge.QRToken != nil && *badge.QRToken != "" {
		if markErr := s.checkinStore.MarkCheckedIn(ctx, *badge.QRToken, checkinDoneTTL); markErr != nil {
			s.logger.Warn("failed to set redis checkin marker after desk badge print", "ticket_id", badge.TicketID, "error", markErr)
		}
	}

	if markedNow {
		s.metrics.RecordCheckinScan(metrics.CheckinResultSuccess)
		if pubErr := s.publisher.Publish(ctx, RoutingKeyCheckinRecorded, map[string]any{
			"event_type":       RoutingKeyCheckinRecorded,
			"ticket_id":        badge.TicketID,
			"event_id":         badge.EventID,
			"attendee_name":    badge.AttendeeName,
			"attendee_email":   badge.AttendeeEmail,
			"attendee_company": badge.AttendeeCompany,
			"attendee_title":   badge.AttendeeTitle,
			"ticket_type_name": badge.TicketTypeName,
			"section":          badge.Section,
			"perks":            badge.Perks,
			"badge_label":      badge.BadgeLabel,
			"checked_in_at":    badge.CheckedInAt,
		}); pubErr != nil {
			s.logger.Error("failed to publish checkin.recorded event from desk", "ticket_id", badge.TicketID, "error", pubErr)
		}
	}

	return badge, nil
}

func (s *TicketingService) CreateWalkInTicket(ctx context.Context, claims *auth.Claims, input CreateWalkInTicketInput) (domain.DeskBadge, error) {
	if input.EventID == uuid.Nil || input.TicketTypeID == uuid.Nil {
		return domain.DeskBadge{}, domain.ErrInvalidInput
	}
	if !canOperateEventDesk(claims, input.EventID) {
		return domain.DeskBadge{}, domain.ErrForbidden
	}

	name := strings.TrimSpace(input.AttendeeName)
	email := strings.ToLower(strings.TrimSpace(input.AttendeeEmail))
	idemKey := strings.TrimSpace(input.IdempotencyKey)
	if name == "" || utf8.RuneCountInString(name) > maxAttendeeNameLength || !strings.Contains(email, "@") || idemKey == "" {
		return domain.DeskBadge{}, domain.ErrInvalidInput
	}

	var method domain.PaymentChannel
	switch strings.ToLower(strings.TrimSpace(input.PaymentMethod)) {
	case string(domain.PaymentChannelFree):
		method = domain.PaymentChannelFree
	case string(domain.PaymentChannelCash):
		method = domain.PaymentChannelCash
	case string(domain.PaymentChannelPOS):
		method = domain.PaymentChannelPOS
	default:
		return domain.DeskBadge{}, domain.ErrInvalidInput
	}

	company, err := normalizeOptionalString(input.AttendeeCompany, maxAttendeeCompanyLength)
	if err != nil {
		return domain.DeskBadge{}, err
	}
	title, err := normalizeOptionalString(input.AttendeeTitle, maxAttendeeTitleLength)
	if err != nil {
		return domain.DeskBadge{}, err
	}

	markCheckedIn := true
	if input.MarkCheckedIn != nil {
		markCheckedIn = *input.MarkCheckedIn
	}

	res, err := s.repo.CreateWalkInTicket(ctx, repository.CreateWalkInTicketParams{
		EventID:         input.EventID,
		TicketTypeID:    input.TicketTypeID,
		OperatorUserID:  claims.UserID,
		IdempotencyKey:  idemKey,
		AttendeeName:    name,
		AttendeeEmail:   email,
		AttendeeCompany: company,
		AttendeeTitle:   title,
		PaymentMethod:   method,
		MarkCheckedIn:   markCheckedIn,
		GenerateQR:      s.generateQRToken,
	})
	if err != nil {
		return domain.DeskBadge{}, err
	}

	if res.AlreadyExists {
		return res.Badge, nil
	}

	if res.TicketType.PriceMinor == 0 {
		s.metrics.RecordTicketIssued(metrics.TicketTypeFree)
	} else {
		s.metrics.RecordTicketIssued(metrics.TicketTypePaid)
	}

	s.publishTicketIssued(ctx, res.Ticket)

	if res.Badge.CheckedInAt != nil && res.Badge.QRToken != nil && *res.Badge.QRToken != "" {
		s.metrics.RecordCheckinScan(metrics.CheckinResultSuccess)
		if markErr := s.checkinStore.MarkCheckedIn(ctx, *res.Badge.QRToken, checkinDoneTTL); markErr != nil {
			s.logger.Warn("failed to set redis checkin marker for walk-in ticket", "ticket_id", res.Badge.TicketID, "error", markErr)
		}
		if pubErr := s.publisher.Publish(ctx, RoutingKeyCheckinRecorded, map[string]any{
			"event_type":       RoutingKeyCheckinRecorded,
			"ticket_id":        res.Badge.TicketID,
			"event_id":         res.Badge.EventID,
			"attendee_name":    res.Badge.AttendeeName,
			"attendee_email":   res.Badge.AttendeeEmail,
			"attendee_company": res.Badge.AttendeeCompany,
			"attendee_title":   res.Badge.AttendeeTitle,
			"ticket_type_name": res.Badge.TicketTypeName,
			"section":          res.Badge.Section,
			"perks":            res.Badge.Perks,
			"badge_label":      res.Badge.BadgeLabel,
			"payment_channel":  res.Badge.PaymentChannel,
			"checked_in_at":    res.Badge.CheckedInAt,
		}); pubErr != nil {
			s.logger.Error("failed to publish checkin.recorded event for walk-in", "ticket_id", res.Badge.TicketID, "error", pubErr)
		}
	}

	return res.Badge, nil
}

func (s *TicketingService) generateQRToken(ticketID, eventID uuid.UUID) (string, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("read random bytes for qr token: %w", err)
	}
	nonceHex := hex.EncodeToString(nonce)

	mac := hmac.New(sha256.New, s.qrSigningSecret)
	if _, err := mac.Write([]byte(eventID.String() + ":" + ticketID.String() + ":" + nonceHex)); err != nil {
		return "", fmt.Errorf("compute qr hmac: %w", err)
	}
	sigHex := hex.EncodeToString(mac.Sum(nil))[:32]

	return "xhb_" + nonceHex + "_" + sigHex, nil
}

func (s *TicketingService) HandleExhibitorPassRequested(ctx context.Context, payload domain.ExhibitorPassRequestedEvent) (domain.Ticket, bool, error) {
	idemKey := strings.TrimSpace(payload.IdempotencyKey)
	exhibitorName := strings.TrimSpace(payload.ExhibitorName)
	attendeeName := strings.TrimSpace(payload.AttendeeName)
	attendeeEmail := strings.ToLower(strings.TrimSpace(payload.AttendeeEmail))

	if idemKey == "" || payload.EventID == uuid.Nil || payload.ExhibitorID == uuid.Nil || exhibitorName == "" ||
		attendeeName == "" || utf8.RuneCountInString(attendeeName) > maxAttendeeNameLength ||
		attendeeEmail == "" || !strings.Contains(attendeeEmail, "@") {
		return domain.Ticket{}, false, domain.ErrInvalidInput
	}

	var ticketTypeName string
	var badgeLabel string
	switch payload.PassKind {
	case domain.PassKindStaff:
		ticketTypeName = "Exhibitor Staff Pass"
		badgeLabel = "Exhibitor"
	case domain.PassKindInvitee:
		ticketTypeName = "Exhibitor Guest Invitation"
		badgeLabel = "Guest"
	default:
		return domain.Ticket{}, false, domain.ErrInvalidInput
	}

	company, err := normalizeOptionalString(payload.AttendeeCompany, maxAttendeeCompanyLength)
	if err != nil {
		return domain.Ticket{}, false, err
	}
	if company == nil && payload.PassKind == domain.PassKindStaff {
		defaultCompany := exhibitorName
		if utf8.RuneCountInString(defaultCompany) > maxAttendeeCompanyLength {
			defaultCompany = string([]rune(defaultCompany)[:maxAttendeeCompanyLength])
		}
		company = &defaultCompany
	}

	title, err := normalizeOptionalString(payload.AttendeeTitle, maxAttendeeTitleLength)
	if err != nil {
		return domain.Ticket{}, false, err
	}

	res, err := s.repo.IssueExhibitorPass(ctx, repository.IssueExhibitorPassParams{
		EventID:         payload.EventID,
		ExhibitorID:     payload.ExhibitorID,
		IdempotencyKey:  idemKey,
		TicketTypeName:  ticketTypeName,
		BadgeLabel:      badgeLabel,
		AttendeeName:    attendeeName,
		AttendeeEmail:   attendeeEmail,
		AttendeeCompany: company,
		AttendeeTitle:   title,
		GenerateQR:      s.generateQRToken,
	})
	if err != nil {
		return domain.Ticket{}, false, err
	}

	if !res.AlreadyExists {
		s.metrics.RecordTicketIssued(metrics.TicketTypeFree)
		s.publishTicketIssuedWithPassMeta(ctx, res.Ticket, string(payload.PassKind), &exhibitorName)
	}

	return res.Ticket, res.AlreadyExists, nil
}

func (s *TicketingService) publishTicketIssued(ctx context.Context, ticket domain.Ticket) {
	s.publishTicketIssuedWithPassMeta(ctx, ticket, string(domain.PassKindStandard), nil)
}

func (s *TicketingService) publishTicketIssuedWithPassMeta(ctx context.Context, ticket domain.Ticket, passKind string, invitedBy *string) {
	qrToken := ""
	if ticket.QRToken != nil {
		qrToken = *ticket.QRToken
	}

	perks := ticket.Perks
	if perks == nil {
		perks = []string{}
	}

	event := domain.TicketIssuedEvent{
		EventType:      RoutingKeyTicketIssued,
		TicketID:       ticket.ID,
		EventID:        ticket.EventID,
		TicketTypeID:   ticket.TicketTypeID,
		TicketTypeName: ticket.TicketTypeName,
		Section:        ticket.Section,
		Perks:          perks,
		BadgeLabel:     ticket.BadgeLabel,
		PassKind:       passKind,
		InvitedBy:      invitedBy,
		UserID:         ticket.UserID,
		AttendeeName:   ticket.AttendeeName,
		AttendeeEmail:  ticket.AttendeeEmail,
		QRToken:        qrToken,
		IssuedAt:       time.Now().UTC(),
	}

	if err := s.publisher.Publish(ctx, RoutingKeyTicketIssued, event); err != nil {
		s.logger.Error("failed to publish ticket.issued event to RabbitMQ",
			"ticket_id", ticket.ID,
			"error", err,
		)
	}
}

func (s *TicketingService) publishTicketCancelled(ctx context.Context, event domain.TicketCancelledEvent) {
	if err := s.publisher.Publish(ctx, RoutingKeyTicketCancelled, event); err != nil {
		s.logger.Error("failed to publish ticket.cancelled event to RabbitMQ",
			"ticket_id", event.TicketID,
			"error", err,
		)
	}
}

func canCancelTicket(ticket domain.Ticket, claims *auth.Claims) bool {
	if claims.Role == domain.RoleSuperAdmin {
		return true
	}
	if ticket.UserID == claims.UserID {
		return true
	}
	if claims.Role == domain.RoleOrganizer || claims.Role == domain.RoleKiosk {
		return claims.EventID == nil || *claims.EventID == ticket.EventID
	}
	return false
}

func canManageTicket(ticket domain.Ticket, claims *auth.Claims) bool {
	if claims.Role == domain.RoleSuperAdmin {
		return true
	}
	if claims.Role == domain.RoleOrganizer {
		return claims.EventID == nil || *claims.EventID == ticket.EventID
	}
	return ticket.UserID == claims.UserID
}

func canOperateEventDesk(claims *auth.Claims, eventID uuid.UUID) bool {
	if claims.Role == domain.RoleSuperAdmin {
		return true
	}
	if claims.Role == domain.RoleOrganizer || claims.Role == domain.RoleKiosk {
		return claims.EventID == nil || *claims.EventID == eventID
	}
	return false
}

func normalizeOptionalString(raw *string, maxLen int) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > maxLen {
		return nil, domain.ErrInvalidInput
	}
	return &trimmed, nil
}

func normalizePerks(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return []string{}, nil
	}
	if len(raw) > maxPerksCount {
		return nil, domain.ErrInvalidInput
	}
	normalized := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || utf8.RuneCountInString(trimmed) > maxPerkLength {
			return nil, domain.ErrInvalidInput
		}
		normalized = append(normalized, trimmed)
	}
	return normalized, nil
}
