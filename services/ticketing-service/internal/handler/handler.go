package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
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
	PromoCode       *string `json:"promo_code"`
	IdempotencyKey  string  `json:"idempotency_key"`
}

type createPromoCodeRequest struct {
	Code          string     `json:"code"`
	DiscountType  string     `json:"discount_type"`
	DiscountValue int        `json:"discount_value"`
	MaxUses       *int       `json:"max_uses"`
	ExpiresAt     *time.Time `json:"expires_at"`
	IsActive      *bool      `json:"is_active"`
}

type patchInt struct {
	Set   bool
	Value *int
}

func (p *patchInt) UnmarshalJSON(data []byte) error {
	p.Set = true
	if string(data) == "null" {
		p.Value = nil
		return nil
	}
	var v int
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	p.Value = &v
	return nil
}

type patchTime struct {
	Set   bool
	Value *time.Time
}

func (p *patchTime) UnmarshalJSON(data []byte) error {
	p.Set = true
	if string(data) == "null" {
		p.Value = nil
		return nil
	}
	var v time.Time
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	p.Value = &v
	return nil
}

type updatePromoCodeRequest struct {
	IsActive  *bool     `json:"is_active"`
	MaxUses   patchInt  `json:"max_uses"`
	ExpiresAt patchTime `json:"expires_at"`
}

type validatePromoCodeRequest struct {
	EventID      string `json:"event_id"`
	TicketTypeID string `json:"ticket_type_id"`
	Code         string `json:"code"`
}

func (h *Handler) CreatePromoCode(w http.ResponseWriter, r *http.Request) {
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

	var req createPromoCodeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	created, err := h.svc.CreatePromoCode(r.Context(), claims, service.CreatePromoCodeInput{
		EventID:       eventID,
		Code:          req.Code,
		DiscountType:  req.DiscountType,
		DiscountValue: req.DiscountValue,
		MaxUses:       req.MaxUses,
		ExpiresAt:     req.ExpiresAt,
		IsActive:      req.IsActive,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"data": created})
}

func (h *Handler) ListPromoCodes(w http.ResponseWriter, r *http.Request) {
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

	promos, err := h.svc.ListPromoCodes(r.Context(), claims, eventID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": promos})
}

func (h *Handler) UpdatePromoCode(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	promoCodeID, err := uuid.Parse(chi.URLParam(r, "promo_code_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "promo_not_found", "Promo code not found.")
		return
	}

	var req updatePromoCodeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var isActive bool
	setIsActive := req.IsActive != nil
	if setIsActive {
		isActive = *req.IsActive
	}

	updated, err := h.svc.UpdatePromoCode(r.Context(), claims, service.UpdatePromoCodeInput{
		PromoCodeID:  promoCodeID,
		SetIsActive:  setIsActive,
		IsActive:     isActive,
		SetMaxUses:   req.MaxUses.Set,
		MaxUses:      req.MaxUses.Value,
		SetExpiresAt: req.ExpiresAt.Set,
		ExpiresAt:    req.ExpiresAt.Value,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": updated})
}

func (h *Handler) ValidatePromoCode(w http.ResponseWriter, r *http.Request) {
	if _, ok := auth.ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	var req validatePromoCodeRequest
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

	res, err := h.svc.ValidatePromoCode(r.Context(), service.ValidatePromoCodeInput{
		EventID:      eventID,
		TicketTypeID: ticketTypeID,
		Code:         req.Code,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": res})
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
		PromoCode:       req.PromoCode,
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

type cancelTicketRequest struct {
	Reason *string `json:"reason"`
}

func (h *Handler) CancelTicket(w http.ResponseWriter, r *http.Request) {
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

	var req cancelTicketRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	res, err := h.svc.CancelTicket(r.Context(), claims, service.CancelTicketInput{
		TicketID: ticketID,
		Reason:   req.Reason,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": res})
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

type joinWaitlistRequest struct {
	AttendeeName  string `json:"attendee_name"`
	AttendeeEmail string `json:"attendee_email"`
}

func (h *Handler) JoinWaitlist(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	ticketTypeID, err := uuid.Parse(chi.URLParam(r, "ticket_type_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Ticket type not found.")
		return
	}

	var req joinWaitlistRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	entry, err := h.svc.JoinWaitlist(r.Context(), claims, service.JoinWaitlistInput{
		TicketTypeID:  ticketTypeID,
		AttendeeName:  req.AttendeeName,
		AttendeeEmail: req.AttendeeEmail,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"data": entry})
}

func (h *Handler) LeaveWaitlist(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	ticketTypeID, err := uuid.Parse(chi.URLParam(r, "ticket_type_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Ticket type not found.")
		return
	}

	entry, err := h.svc.LeaveWaitlist(r.Context(), claims, ticketTypeID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": entry})
}

func (h *Handler) ListMyWaitlist(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	entries, err := h.svc.ListMyWaitlist(r.Context(), claims)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": entries})
}

func (h *Handler) ListEventWaitlist(w http.ResponseWriter, r *http.Request) {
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

	entries, err := h.svc.ListEventWaitlist(r.Context(), claims, eventID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": entries})
}

func (h *Handler) GetEventSummary(w http.ResponseWriter, r *http.Request) {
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

	summary, err := h.svc.GetEventSummary(r.Context(), claims, eventID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": summary})
}

func (h *Handler) ExportEventAttendeesCSV(w http.ResponseWriter, r *http.Request) {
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

	var ticketTypeID *uuid.UUID
	if rawTT := strings.TrimSpace(r.URL.Query().Get("ticket_type_id")); rawTT != "" {
		parsed, parseErr := uuid.Parse(rawTT)
		if parseErr != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_input", "ticket_type_id query parameter must be a valid UUID.")
			return
		}
		ticketTypeID = &parsed
	}

	rows, err := h.svc.ExportEventAttendees(r.Context(), claims, service.ExportEventAttendeesInput{
		EventID:        eventID,
		Status:         r.URL.Query().Get("status"),
		TicketTypeID:   ticketTypeID,
		PaymentChannel: r.URL.Query().Get("payment_channel"),
		Query:          r.URL.Query().Get("q"),
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="attendees-%s.csv"`, eventID.String()))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	// UTF-8 BOM so Excel opens Turkish and international UTF-8 text cleanly.
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return
	}

	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"ticket_id",
		"attendee_name",
		"attendee_email",
		"attendee_company",
		"attendee_title",
		"ticket_type",
		"badge_label",
		"section",
		"status",
		"payment_channel",
		"discount_minor",
		"final_price_minor",
		"currency",
		"checked_in_at",
		"created_at",
	}); err != nil {
		return
	}

	for _, row := range rows {
		checkedInStr := ""
		if row.CheckedInAt != nil {
			checkedInStr = row.CheckedInAt.UTC().Format(time.RFC3339)
		}
		if err := cw.Write([]string{
			row.TicketID.String(),
			SanitizeCSVCell(row.AttendeeName),
			SanitizeCSVCell(row.AttendeeEmail),
			SanitizeCSVCell(derefString(row.AttendeeCompany)),
			SanitizeCSVCell(derefString(row.AttendeeTitle)),
			SanitizeCSVCell(row.TicketType),
			SanitizeCSVCell(derefString(row.BadgeLabel)),
			SanitizeCSVCell(derefString(row.Section)),
			string(row.Status),
			string(row.PaymentChannel),
			strconv.FormatInt(row.DiscountMinor, 10),
			strconv.FormatInt(row.FinalPriceMinor, 10),
			row.Currency,
			checkedInStr,
			row.CreatedAt.UTC().Format(time.RFC3339),
		}); err != nil {
			return
		}
	}
	cw.Flush()
}

// SanitizeCSVCell guards against Excel/spreadsheet formula injection.
func SanitizeCSVCell(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		return "'" + value
	default:
		return value
	}
}

func derefString(ptr *string) string {
	if ptr == nil {
		return ""
	}
	return *ptr
}

type createWebhookEndpointRequest struct {
	URL              string   `json:"url"`
	Description      *string  `json:"description"`
	SubscribedEvents []string `json:"subscribed_events"`
	IsActive         *bool    `json:"is_active"`
}

type patchStringSlice struct {
	Set   bool
	Value []string
}

func (p *patchStringSlice) UnmarshalJSON(data []byte) error {
	p.Set = true
	if string(data) == "null" {
		p.Value = nil
		return nil
	}
	var s []string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	p.Value = s
	return nil
}

type updateWebhookEndpointRequest struct {
	URL              patchString      `json:"url"`
	Description      patchString      `json:"description"`
	SubscribedEvents patchStringSlice `json:"subscribed_events"`
	IsActive         *bool            `json:"is_active"`
}

func (h *Handler) CreateWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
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

	var req createWebhookEndpointRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	created, err := h.svc.CreateWebhookEndpoint(r.Context(), claims, service.CreateWebhookEndpointInput{
		EventID:          eventID,
		URL:              req.URL,
		Description:      req.Description,
		SubscribedEvents: req.SubscribedEvents,
		IsActive:         req.IsActive,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"data": created})
}

func (h *Handler) ListWebhookEndpoints(w http.ResponseWriter, r *http.Request) {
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

	endpoints, err := h.svc.ListWebhookEndpoints(r.Context(), claims, eventID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": endpoints})
}

func (h *Handler) UpdateWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	webhookID, err := uuid.Parse(chi.URLParam(r, "webhook_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Webhook endpoint not found.")
		return
	}

	var req updateWebhookEndpointRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	if req.URL.Set && req.URL.Value == nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_webhook_url", "Webhook URL cannot be null.")
		return
	}

	var urlVal string
	if req.URL.Value != nil {
		urlVal = *req.URL.Value
	}
	var isActiveVal bool
	setIsActive := req.IsActive != nil
	if setIsActive {
		isActiveVal = *req.IsActive
	}

	updated, err := h.svc.UpdateWebhookEndpoint(r.Context(), claims, service.UpdateWebhookEndpointInput{
		WebhookID:           webhookID,
		SetURL:              req.URL.Set,
		URL:                 urlVal,
		SetDescription:      req.Description.Set,
		Description:         req.Description.Value,
		SetSubscribedEvents: req.SubscribedEvents.Set,
		SubscribedEvents:    req.SubscribedEvents.Value,
		SetIsActive:         setIsActive,
		IsActive:            isActiveVal,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": updated})
}

func (h *Handler) DeleteWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	webhookID, err := uuid.Parse(chi.URLParam(r, "webhook_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Webhook endpoint not found.")
		return
	}

	if err := h.svc.DeleteWebhookEndpoint(r.Context(), claims, webhookID); err != nil {
		h.handleDomainError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ListWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	webhookID, err := uuid.Parse(chi.URLParam(r, "webhook_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Webhook endpoint not found.")
		return
	}

	limit := 0
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, parseErr := strconv.Atoi(rawLimit)
		if parseErr != nil || parsed <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "invalid_input", "limit query parameter must be a positive integer.")
			return
		}
		limit = parsed
	}

	deliveries, err := h.svc.ListWebhookDeliveries(r.Context(), claims, webhookID, limit)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": deliveries})
}

func (h *Handler) SendTestWebhook(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	webhookID, err := uuid.Parse(chi.URLParam(r, "webhook_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Webhook endpoint not found.")
		return
	}

	delivery, err := h.svc.SendTestWebhook(r.Context(), claims, webhookID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": delivery})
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

func (h *Handler) GetCheckinSnapshot(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	eventID, err := uuid.Parse(chi.URLParam(r, "event_id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id must be a valid UUID.")
		return
	}

	snapshot, err := h.svc.GetCheckinSnapshot(r.Context(), claims, eventID)
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"data":      snapshot.Passes,
		"synced_at": snapshot.SyncedAt,
		"total":     snapshot.Total,
	})
}

type checkinSyncRecordRequest struct {
	QRToken     string `json:"qr_token"`
	CheckedInAt string `json:"checked_in_at"`
}

type checkinSyncRequest struct {
	DeviceID string                     `json:"device_id"`
	Records  []checkinSyncRecordRequest `json:"records"`
}

func (h *Handler) SyncOfflineCheckIns(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Unauthenticated.")
		return
	}

	eventID, err := uuid.Parse(chi.URLParam(r, "event_id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "event_id must be a valid UUID.")
		return
	}

	var req checkinSyncRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	records := make([]service.CheckinSyncRecordInput, 0, len(req.Records))
	for _, rec := range req.Records {
		records = append(records, service.CheckinSyncRecordInput{
			QRToken:     rec.QRToken,
			CheckedInAt: rec.CheckedInAt,
		})
	}

	res, err := h.svc.SyncOfflineCheckIns(r.Context(), claims, service.CheckinSyncInput{
		EventID:  eventID,
		DeviceID: req.DeviceID,
		Records:  records,
	})
	if err != nil {
		h.handleDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": res})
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
	case errors.Is(err, domain.ErrDuplicatePromoCode):
		writeError(w, http.StatusConflict, "duplicate_promo_code", "A promo code with this code already exists for this event.")
	case errors.Is(err, domain.ErrPromoNotFound):
		writeError(w, http.StatusNotFound, "promo_not_found", "Promo code not found.")
	case errors.Is(err, domain.ErrPromoInactive):
		writeError(w, http.StatusBadRequest, "promo_inactive", "Promo code is not active.")
	case errors.Is(err, domain.ErrPromoExpired):
		writeError(w, http.StatusBadRequest, "promo_expired", "Promo code has expired.")
	case errors.Is(err, domain.ErrPromoQuotaExceeded):
		writeError(w, http.StatusConflict, "promo_quota_exceeded", "Promo code usage limit has been reached.")
	case errors.Is(err, domain.ErrTicketAlreadyCancelled):
		writeError(w, http.StatusConflict, "ticket_already_cancelled", "Ticket has already been cancelled.")
	case errors.Is(err, domain.ErrCannotCancelCheckedInTicket):
		writeError(w, http.StatusConflict, "cannot_cancel_checked_in_ticket", "Checked-in tickets cannot be cancelled.")
	case errors.Is(err, domain.ErrTierNotSoldOut):
		writeError(w, http.StatusConflict, "tier_not_sold_out", "This ticket tier still has available spots.")
	case errors.Is(err, domain.ErrAlreadyOnWaitlist):
		writeError(w, http.StatusConflict, "already_on_waitlist", "You are already on the waitlist for this tier.")
	case errors.Is(err, domain.ErrInvalidWebhookURL):
		writeError(w, http.StatusUnprocessableEntity, "invalid_webhook_url", "Webhook URL must be a valid public http:// or https:// address.")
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
