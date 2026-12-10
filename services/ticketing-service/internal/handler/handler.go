package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/auth"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type HealthPinger interface {
	Ping(ctx context.Context) error
}

type Handler struct {
	svc        *service.TicketingService
	pgHealth   HealthPinger
	redisPing  HealthPinger
	rabbitPing HealthPinger
	logger     *slog.Logger
}

func NewHandler(
	svc *service.TicketingService,
	pgHealth HealthPinger,
	redisPing HealthPinger,
	rabbitPing HealthPinger,
	logger *slog.Logger,
) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		svc:        svc,
		pgHealth:   pgHealth,
		redisPing:  redisPing,
		rabbitPing: rabbitPing,
		logger:     logger,
	}
}

func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	deps := map[string]string{
		"postgres": "connected",
		"redis":    "connected",
		"rabbitmq": "connected",
	}
	healthy := true

	if h.pgHealth == nil || h.pgHealth.Ping(ctx) != nil {
		deps["postgres"] = "disconnected"
		healthy = false
	}
	if h.redisPing == nil || h.redisPing.Ping(ctx) != nil {
		deps["redis"] = "disconnected"
		healthy = false
	}
	if h.rabbitPing == nil || h.rabbitPing.Ping(ctx) != nil {
		deps["rabbitmq"] = "disconnected"
		healthy = false
	}

	if healthy {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":       "ok",
			"service":      "ticketing-service",
			"dependencies": deps,
		})
		return
	}

	writeJSON(w, http.StatusServiceUnavailable, map[string]any{
		"status":       "error",
		"service":      "ticketing-service",
		"dependencies": deps,
	})
}

type createTicketTypeRequest struct {
	EventID       string     `json:"event_id"`
	Name          string     `json:"name"`
	PriceMinor    int64      `json:"price_minor"`
	Currency      string     `json:"currency"`
	Quota         int        `json:"quota"`
	IsActive      *bool      `json:"is_active"`
	Section       *string    `json:"section"`
	Perks         []string   `json:"perks"`
	BadgeLabel    *string    `json:"badge_label"`
	SalesStartsAt *time.Time `json:"sales_starts_at"`
	SalesEndsAt   *time.Time `json:"sales_ends_at"`
	MaxPerUser    *int       `json:"max_per_user"`
}

func (h *Handler) CreateTicketType(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	var req createTicketTypeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	eventID, err := uuid.Parse(req.EventID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id must be a valid UUID.")
		return
	}

	created, err := h.svc.CreateTicketType(r.Context(), claims, service.CreateTicketTypeInput{
		EventID:       eventID,
		Name:          req.Name,
		PriceMinor:    req.PriceMinor,
		Currency:      req.Currency,
		Quota:         req.Quota,
		IsActive:      req.IsActive,
		Section:       req.Section,
		Perks:         req.Perks,
		BadgeLabel:    req.BadgeLabel,
		SalesStartsAt: req.SalesStartsAt,
		SalesEndsAt:   req.SalesEndsAt,
		MaxPerUser:    req.MaxPerUser,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"data": created})
}

func (h *Handler) ListTicketTypes(w http.ResponseWriter, r *http.Request) {
	rawEventID := r.URL.Query().Get("event_id")
	eventID, err := uuid.Parse(rawEventID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id query parameter must be a valid UUID.")
		return
	}

	types, err := h.svc.ListActiveTicketTypes(r.Context(), eventID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": types})
}

type setEventCapacityRequest struct {
	MaxCapacity *int `json:"max_capacity"`
}

func (h *Handler) SetEventCapacity(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	eventID, err := uuid.Parse(chi.URLParam(r, "event_id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id path parameter must be a valid UUID.")
		return
	}

	var req setEventCapacityRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	capacity, err := h.svc.SetEventCapacity(r.Context(), claims, eventID, req.MaxCapacity)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": capacity})
}

func (h *Handler) GetEventCapacity(w http.ResponseWriter, r *http.Request) {
	eventID, err := uuid.Parse(chi.URLParam(r, "event_id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id path parameter must be a valid UUID.")
		return
	}

	capacity, err := h.svc.GetEventCapacity(r.Context(), eventID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": capacity})
}

type purchaseTicketRequest struct {
	EventID         string  `json:"event_id"`
	TicketTypeID    string  `json:"ticket_type_id"`
	AttendeeName    string  `json:"attendee_name"`
	AttendeeEmail   string  `json:"attendee_email"`
	AttendeeCompany *string `json:"attendee_company"`
	AttendeeTitle   *string `json:"attendee_title"`
	IdempotencyKey  string  `json:"idempotency_key"`
}

func (h *Handler) PurchaseTicket(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	var req purchaseTicketRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	eventID, err := uuid.Parse(req.EventID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id must be a valid UUID.")
		return
	}

	ticketTypeID, err := uuid.Parse(req.TicketTypeID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "ticket_type_id must be a valid UUID.")
		return
	}

	ticket, err := h.svc.PurchaseTicket(r.Context(), claims, service.PurchaseTicketInput{
		EventID:         eventID,
		TicketTypeID:    ticketTypeID,
		AttendeeName:    req.AttendeeName,
		AttendeeEmail:   req.AttendeeEmail,
		AttendeeCompany: req.AttendeeCompany,
		AttendeeTitle:   req.AttendeeTitle,
		IdempotencyKey:  req.IdempotencyKey,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"data": ticket})
}

func (h *Handler) FinalizeTicket(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	ticketID, err := uuid.Parse(chi.URLParam(r, "ticket_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Ticket not found.")
		return
	}

	ticket, err := h.svc.FinalizeTicket(r.Context(), claims, ticketID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": ticket})
}

func (h *Handler) ListMyTickets(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	tickets, err := h.svc.ListMyTickets(r.Context(), claims)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": tickets})
}

type checkinScanRequest struct {
	QRToken string `json:"qr_token"`
	EventID string `json:"event_id"`
}

func (h *Handler) ScanCheckIn(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	var req checkinScanRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	eventID, err := uuid.Parse(req.EventID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id must be a valid UUID.")
		return
	}

	badge, err := h.svc.ScanCheckIn(r.Context(), claims, service.CheckinScanInput{
		QRToken: req.QRToken,
		EventID: eventID,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": badge})
}

type patchString struct {
	Set   bool
	Value *string
}

func (p *patchString) UnmarshalJSON(data []byte) error {
	p.Set = true
	if string(data) == "null" {
		p.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	p.Value = &s
	return nil
}

type updateDeskAttendeeRequest struct {
	AttendeeName    patchString `json:"attendee_name"`
	AttendeeCompany patchString `json:"attendee_company"`
	AttendeeTitle   patchString `json:"attendee_title"`
}

type printDeskBadgeRequest struct {
	MarkCheckedIn bool `json:"mark_checked_in"`
}

func (h *Handler) ListDeskAttendees(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	eventID, err := uuid.Parse(chi.URLParam(r, "event_id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id path parameter must be a valid UUID.")
		return
	}

	limit := 0
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		parsed, parseErr := strconv.Atoi(rawLimit)
		if parseErr != nil || parsed <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "invalid_input", "limit query parameter must be a positive integer.")
			return
		}
		limit = parsed
	}

	attendees, err := h.svc.ListDeskAttendees(r.Context(), claims, service.ListDeskAttendeesInput{
		EventID: eventID,
		Query:   r.URL.Query().Get("q"),
		Status:  r.URL.Query().Get("status"),
		Limit:   limit,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": attendees})
}

func (h *Handler) UpdateDeskAttendee(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	ticketID, err := uuid.Parse(chi.URLParam(r, "ticket_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Ticket not found.")
		return
	}

	var req updateDeskAttendeeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	if req.AttendeeName.Set && req.AttendeeName.Value == nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "attendee_name cannot be null.")
		return
	}

	var nameVal string
	if req.AttendeeName.Value != nil {
		nameVal = *req.AttendeeName.Value
	}

	updated, err := h.svc.UpdateDeskAttendee(r.Context(), claims, service.UpdateDeskAttendeeInput{
		TicketID:        ticketID,
		SetName:         req.AttendeeName.Set,
		AttendeeName:    nameVal,
		SetCompany:      req.AttendeeCompany.Set,
		AttendeeCompany: req.AttendeeCompany.Value,
		SetTitle:        req.AttendeeTitle.Set,
		AttendeeTitle:   req.AttendeeTitle.Value,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": updated})
}

func (h *Handler) PrintDeskBadge(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	ticketID, err := uuid.Parse(chi.URLParam(r, "ticket_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Ticket not found.")
		return
	}

	var req printDeskBadgeRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	badge, err := h.svc.PrintDeskBadge(r.Context(), claims, service.PrintDeskBadgeInput{
		TicketID:      ticketID,
		MarkCheckedIn: req.MarkCheckedIn,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": badge})
}

type createWalkInTicketRequest struct {
	EventID         string  `json:"event_id"`
	TicketTypeID    string  `json:"ticket_type_id"`
	AttendeeName    string  `json:"attendee_name"`
	AttendeeEmail   string  `json:"attendee_email"`
	AttendeeCompany *string `json:"attendee_company"`
	AttendeeTitle   *string `json:"attendee_title"`
	PaymentMethod   string  `json:"payment_method"`
	MarkCheckedIn   *bool   `json:"mark_checked_in"`
	IdempotencyKey  string  `json:"idempotency_key"`
}

func (h *Handler) CreateWalkInTicket(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	var req createWalkInTicketRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	eventID, err := uuid.Parse(req.EventID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id must be a valid UUID.")
		return
	}

	ticketTypeID, err := uuid.Parse(req.TicketTypeID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "ticket_type_id must be a valid UUID.")
		return
	}

	badge, err := h.svc.CreateWalkInTicket(r.Context(), claims, service.CreateWalkInTicketInput{
		EventID:         eventID,
		TicketTypeID:    ticketTypeID,
		AttendeeName:    req.AttendeeName,
		AttendeeEmail:   req.AttendeeEmail,
		AttendeeCompany: req.AttendeeCompany,
		AttendeeTitle:   req.AttendeeTitle,
		PaymentMethod:   req.PaymentMethod,
		MarkCheckedIn:   req.MarkCheckedIn,
		IdempotencyKey:  req.IdempotencyKey,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"data": badge})
}

func (h *Handler) handleDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "One or more request fields are invalid.")
	case errors.Is(err, domain.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "Forbidden.")
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Resource not found.")
	case errors.Is(err, domain.ErrSoldOut):
		writeError(w, http.StatusConflict, "sold_out", "Ticket type quota is exhausted.")
	case errors.Is(err, domain.ErrTicketInactive):
		writeError(w, http.StatusConflict, "ticket_inactive", "Ticket type is not active.")
	case errors.Is(err, domain.ErrAlreadyCheckedIn):
		writeError(w, http.StatusConflict, "already_checked_in", "Ticket has already been checked in.")
	case errors.Is(err, domain.ErrPaymentPending):
		writeError(w, http.StatusConflict, "payment_still_pending", "Payment has not been completed yet.")
	case errors.Is(err, domain.ErrInvalidState):
		writeError(w, http.StatusConflict, "invalid_state", "Ticket is not in a valid state for this operation.")
	case errors.Is(err, domain.ErrIdempotencyConflict):
		writeError(w, http.StatusConflict, "idempotency_conflict", "Idempotency key has already been used by another user.")
	case errors.Is(err, domain.ErrSalesNotStarted):
		writeError(w, http.StatusBadRequest, "sales_not_started", "Ticket sales have not started yet.")
	case errors.Is(err, domain.ErrSalesEnded):
		writeError(w, http.StatusBadRequest, "sales_ended", "Ticket sales have ended.")
	case errors.Is(err, domain.ErrPerUserLimitReached):
		writeError(w, http.StatusConflict, "per_user_limit_reached", "Maximum ticket limit per user reached for this tier.")
	case errors.Is(err, domain.ErrEventCapacityReached):
		writeError(w, http.StatusConflict, "event_capacity_reached", "Event total venue capacity has been reached.")
	case errors.Is(err, domain.ErrPaymentUpstream):
		writeError(w, http.StatusBadGateway, "payment_service_error", "Failed to communicate with payment service.")
	default:
		h.logger.Error("unhandled server error", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Internal server error.")
	}
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		return
	}
}

func writeError(w http.ResponseWriter, statusCode int, code, message string) {
	writeJSON(w, statusCode, map[string]string{
		"error":   code,
		"message": message,
	})
}
