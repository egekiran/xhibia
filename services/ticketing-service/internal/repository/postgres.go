package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ReserveTicketParams struct {
	EventID         uuid.UUID
	TicketTypeID    uuid.UUID
	UserID          uuid.UUID
	IdempotencyKey  string
	AttendeeName    string
	AttendeeEmail   string
	AttendeeCompany *string
	AttendeeTitle   *string
	PromoCode       string
	GenerateQR      func(ticketID, eventID uuid.UUID) (string, error)
}

type UpdatePromoCodeParams struct {
	ID           uuid.UUID
	SetIsActive  bool
	IsActive     bool
	SetMaxUses   bool
	MaxUses      *int
	SetExpiresAt bool
	ExpiresAt    *time.Time
}

type ListDeskAttendeesParams struct {
	EventID uuid.UUID
	Query   string
	Status  *domain.TicketStatus
	Limit   int
}

type UpdateDeskAttendeeParams struct {
	TicketID        uuid.UUID
	AttendeeName    *string
	SetCompany      bool
	AttendeeCompany *string
	SetTitle        bool
	AttendeeTitle   *string
}

type CreateWalkInTicketParams struct {
	EventID         uuid.UUID
	TicketTypeID    uuid.UUID
	OperatorUserID  uuid.UUID
	IdempotencyKey  string
	AttendeeName    string
	AttendeeEmail   string
	AttendeeCompany *string
	AttendeeTitle   *string
	PaymentMethod   domain.PaymentChannel
	MarkCheckedIn   bool
	GenerateQR      func(ticketID, eventID uuid.UUID) (string, error)
}

type CreateWalkInTicketResult struct {
	Ticket        domain.Ticket
	TicketType    domain.TicketType
	Badge         domain.DeskBadge
	AlreadyExists bool
}

type IssueExhibitorPassParams struct {
	EventID         uuid.UUID
	ExhibitorID     uuid.UUID
	IdempotencyKey  string
	TicketTypeName  string
	BadgeLabel      string
	AttendeeName    string
	AttendeeEmail   string
	AttendeeCompany *string
	AttendeeTitle   *string
	GenerateQR      func(ticketID, eventID uuid.UUID) (string, error)
}

type IssueExhibitorPassResult struct {
	Ticket        domain.Ticket
	AlreadyExists bool
}

type ReserveTicketResult struct {
	Ticket          domain.Ticket
	TicketType      domain.TicketType
	FinalPriceMinor int64
	AlreadyExists   bool
}

type PostgresTicketRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresTicketRepository(pool *pgxpool.Pool) *PostgresTicketRepository {
	return &PostgresTicketRepository{pool: pool}
}

func (r *PostgresTicketRepository) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}

func (r *PostgresTicketRepository) CreateTicketType(ctx context.Context, tt domain.TicketType) (domain.TicketType, error) {
	if tt.ID == uuid.Nil {
		tt.ID = uuid.New()
	}

	perks := tt.Perks
	if perks == nil {
		perks = []string{}
	}
	perksJSON, err := json.Marshal(perks)
	if err != nil {
		return domain.TicketType{}, fmt.Errorf("marshal ticket type perks: %w", err)
	}

	row := r.pool.QueryRow(ctx, `
		INSERT INTO ticket_types (
			id, event_id, name, price_minor, currency, quota, sold_count, is_active,
			section, perks, badge_label, sales_starts_at, sales_ends_at, max_per_user
		)
		VALUES ($1, $2, $3, $4, $5, $6, 0, $7, $8, $9::jsonb, $10, $11, $12, $13)
		RETURNING id, event_id, name, price_minor, currency, quota, sold_count, is_active,
		          section, perks, badge_label, sales_starts_at, sales_ends_at, max_per_user,
		          created_at, updated_at
	`, tt.ID, tt.EventID, tt.Name, tt.PriceMinor, tt.Currency, tt.Quota, tt.IsActive,
		tt.Section, perksJSON, tt.BadgeLabel, tt.SalesStartsAt, tt.SalesEndsAt, tt.MaxPerUser)

	created, err := scanTicketType(row)
	if err != nil {
		return domain.TicketType{}, fmt.Errorf("insert ticket type: %w", err)
	}
	return created, nil
}

func (r *PostgresTicketRepository) ListActiveTicketTypes(ctx context.Context, eventID uuid.UUID) ([]domain.TicketType, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, event_id, name, price_minor, currency, quota, sold_count, is_active,
		       section, perks, badge_label, sales_starts_at, sales_ends_at, max_per_user,
		       created_at, updated_at
		FROM ticket_types
		WHERE event_id = $1 AND is_active = TRUE
		ORDER BY price_minor ASC, created_at ASC
	`, eventID)
	if err != nil {
		return nil, fmt.Errorf("list active ticket types: %w", err)
	}
	defer rows.Close()

	types := make([]domain.TicketType, 0)
	for rows.Next() {
		tt, scanErr := scanTicketType(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan ticket type: %w", scanErr)
		}
		types = append(types, tt)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ticket types: %w", err)
	}
	return types, nil
}

func (r *PostgresTicketRepository) GetTicketTypeByID(ctx context.Context, eventID, ticketTypeID uuid.UUID) (domain.TicketType, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, event_id, name, price_minor, currency, quota, sold_count, is_active,
		       section, perks, badge_label, sales_starts_at, sales_ends_at, max_per_user,
		       created_at, updated_at
		FROM ticket_types
		WHERE id = $1 AND event_id = $2
	`, ticketTypeID, eventID)

	tt, err := scanTicketType(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.TicketType{}, domain.ErrNotFound
		}
		return domain.TicketType{}, fmt.Errorf("get ticket type by id: %w", err)
	}
	return tt, nil
}

func (r *PostgresTicketRepository) CreatePromoCode(ctx context.Context, promo domain.PromoCode) (domain.PromoCode, error) {
	if promo.ID == uuid.Nil {
		promo.ID = uuid.New()
	}

	row := r.pool.QueryRow(ctx, `
		INSERT INTO promo_codes (
			id, event_id, code, discount_type, discount_value, max_uses, used_count, expires_at, is_active
		)
		VALUES ($1, $2, $3, $4, $5, $6, 0, $7, $8)
		RETURNING id, event_id, code, discount_type, discount_value, max_uses, used_count, expires_at, is_active, created_at
	`, promo.ID, promo.EventID, promo.Code, string(promo.DiscountType), promo.DiscountValue,
		promo.MaxUses, promo.ExpiresAt, promo.IsActive)

	created, err := scanPromoCode(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.PromoCode{}, domain.ErrDuplicatePromoCode
		}
		return domain.PromoCode{}, fmt.Errorf("insert promo code: %w", err)
	}
	return created, nil
}

func (r *PostgresTicketRepository) ListPromoCodes(ctx context.Context, eventID uuid.UUID) ([]domain.PromoCode, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, event_id, code, discount_type, discount_value, max_uses, used_count, expires_at, is_active, created_at
		FROM promo_codes
		WHERE event_id = $1
		ORDER BY created_at DESC
	`, eventID)
	if err != nil {
		return nil, fmt.Errorf("list promo codes: %w", err)
	}
	defer rows.Close()

	promos := make([]domain.PromoCode, 0)
	for rows.Next() {
		p, scanErr := scanPromoCode(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan promo code: %w", scanErr)
		}
		promos = append(promos, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate promo codes: %w", err)
	}
	return promos, nil
}

func (r *PostgresTicketRepository) GetPromoCodeByID(ctx context.Context, promoCodeID uuid.UUID) (domain.PromoCode, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, event_id, code, discount_type, discount_value, max_uses, used_count, expires_at, is_active, created_at
		FROM promo_codes
		WHERE id = $1
	`, promoCodeID)

	p, err := scanPromoCode(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PromoCode{}, domain.ErrPromoNotFound
		}
		return domain.PromoCode{}, fmt.Errorf("get promo code by id: %w", err)
	}
	return p, nil
}

func (r *PostgresTicketRepository) GetPromoCodeByEventAndCode(ctx context.Context, eventID uuid.UUID, code string) (domain.PromoCode, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, event_id, code, discount_type, discount_value, max_uses, used_count, expires_at, is_active, created_at
		FROM promo_codes
		WHERE event_id = $1 AND code = $2
	`, eventID, code)

	p, err := scanPromoCode(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PromoCode{}, domain.ErrPromoNotFound
		}
		return domain.PromoCode{}, fmt.Errorf("get promo code by event and code: %w", err)
	}
	return p, nil
}

func (r *PostgresTicketRepository) UpdatePromoCode(ctx context.Context, params UpdatePromoCodeParams) (domain.PromoCode, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.PromoCode{}, fmt.Errorf("begin update promo code tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	row := tx.QueryRow(ctx, `
		SELECT id, event_id, code, discount_type, discount_value, max_uses, used_count, expires_at, is_active, created_at
		FROM promo_codes
		WHERE id = $1
		FOR UPDATE
	`, params.ID)

	existing, err := scanPromoCode(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PromoCode{}, domain.ErrPromoNotFound
		}
		return domain.PromoCode{}, fmt.Errorf("lock promo code for update: %w", err)
	}

	nextActive := existing.IsActive
	if params.SetIsActive {
		nextActive = params.IsActive
	}
	nextMaxUses := existing.MaxUses
	if params.SetMaxUses {
		nextMaxUses = params.MaxUses
	}
	nextExpiresAt := existing.ExpiresAt
	if params.SetExpiresAt {
		nextExpiresAt = params.ExpiresAt
	}

	updatedRow := tx.QueryRow(ctx, `
		UPDATE promo_codes
		SET is_active = $2, max_uses = $3, expires_at = $4
		WHERE id = $1
		RETURNING id, event_id, code, discount_type, discount_value, max_uses, used_count, expires_at, is_active, created_at
	`, existing.ID, nextActive, nextMaxUses, nextExpiresAt)

	updated, err := scanPromoCode(updatedRow)
	if err != nil {
		return domain.PromoCode{}, fmt.Errorf("update promo code: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.PromoCode{}, fmt.Errorf("commit update promo code tx: %w", err)
	}
	return updated, nil
}

func (r *PostgresTicketRepository) SetEventCapacity(ctx context.Context, eventID uuid.UUID, maxCapacity *int) (domain.EventCapacity, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.EventCapacity{}, fmt.Errorf("begin set event capacity tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	if maxCapacity == nil {
		if _, err := tx.Exec(ctx, `DELETE FROM event_capacities WHERE event_id = $1`, eventID); err != nil {
			return domain.EventCapacity{}, fmt.Errorf("clear event capacity: %w", err)
		}
	} else {
		if _, err := tx.Exec(ctx, `
			INSERT INTO event_capacities (event_id, max_capacity, updated_at)
			VALUES ($1, $2, NOW())
			ON CONFLICT (event_id)
			DO UPDATE SET max_capacity = EXCLUDED.max_capacity, updated_at = NOW()
		`, eventID, *maxCapacity); err != nil {
			return domain.EventCapacity{}, fmt.Errorf("upsert event capacity: %w", err)
		}
	}

	var totalSold int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(sold_count), 0)
		FROM ticket_types
		WHERE event_id = $1
	`, eventID).Scan(&totalSold); err != nil {
		return domain.EventCapacity{}, fmt.Errorf("sum event sold_count: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.EventCapacity{}, fmt.Errorf("commit set event capacity tx: %w", err)
	}

	return buildEventCapacity(eventID, maxCapacity, totalSold), nil
}

func (r *PostgresTicketRepository) GetEventCapacity(ctx context.Context, eventID uuid.UUID) (domain.EventCapacity, error) {
	var maxCapVal int
	var maxCapacity *int
	err := r.pool.QueryRow(ctx, `
		SELECT max_capacity
		FROM event_capacities
		WHERE event_id = $1
	`, eventID).Scan(&maxCapVal)
	if err == nil {
		maxCapacity = &maxCapVal
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return domain.EventCapacity{}, fmt.Errorf("get event capacity: %w", err)
	}

	var totalSold int
	if err := r.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(sold_count), 0)
		FROM ticket_types
		WHERE event_id = $1
	`, eventID).Scan(&totalSold); err != nil {
		return domain.EventCapacity{}, fmt.Errorf("sum event sold_count: %w", err)
	}

	return buildEventCapacity(eventID, maxCapacity, totalSold), nil
}

func buildEventCapacity(eventID uuid.UUID, maxCapacity *int, totalSold int) domain.EventCapacity {
	var remaining *int
	if maxCapacity != nil {
		rem := max(0, *maxCapacity-totalSold)
		remaining = &rem
	}
	return domain.EventCapacity{
		EventID:     eventID,
		MaxCapacity: maxCapacity,
		TotalSold:   totalSold,
		Remaining:   remaining,
	}
}

// ReserveAndCreateTicket atomically locks event capacity (if configured) and the ticket_type row
// with SELECT ... FOR UPDATE, validates sales windows, per-user limits, overall event capacity,
// and tier quota, increments sold_count, and creates the ticket inside a single ACID transaction.
func (r *PostgresTicketRepository) ReserveAndCreateTicket(ctx context.Context, params ReserveTicketParams) (ReserveTicketResult, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ReserveTicketResult{}, fmt.Errorf("begin reserve ticket tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	// Idempotency check first inside transaction.
	existing, err := getTicketByIdempotencyKeyTx(ctx, tx, params.IdempotencyKey)
	if err == nil {
		if existing.UserID != params.UserID {
			return ReserveTicketResult{}, domain.ErrIdempotencyConflict
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return ReserveTicketResult{}, fmt.Errorf("commit idempotent ticket lookup: %w", commitErr)
		}
		return ReserveTicketResult{Ticket: existing, AlreadyExists: true}, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return ReserveTicketResult{}, err
	}

	// Lock event_capacities row first (if configured) to preserve strict lock hierarchy across tiers.
	var eventMaxCap int
	hasEventCap := false
	if err := tx.QueryRow(ctx, `
		SELECT max_capacity
		FROM event_capacities
		WHERE event_id = $1
		FOR UPDATE
	`, params.EventID).Scan(&eventMaxCap); err == nil {
		hasEventCap = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ReserveTicketResult{}, fmt.Errorf("lock event capacity: %w", err)
	}

	// Lock ticket type row to prevent overselling and serialize per-user limit checks.
	row := tx.QueryRow(ctx, `
		SELECT id, event_id, name, price_minor, currency, quota, sold_count, is_active,
		       section, perks, badge_label, sales_starts_at, sales_ends_at, max_per_user,
		       created_at, updated_at
		FROM ticket_types
		WHERE id = $1 AND event_id = $2
		FOR UPDATE
	`, params.TicketTypeID, params.EventID)

	tt, err := scanTicketType(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ReserveTicketResult{}, domain.ErrNotFound
		}
		return ReserveTicketResult{}, fmt.Errorf("lock ticket type: %w", err)
	}

	if !tt.IsActive {
		return ReserveTicketResult{}, domain.ErrTicketInactive
	}

	// 1. Sales window enforcement.
	now := time.Now().UTC()
	if tt.SalesStartsAt != nil && now.Before(*tt.SalesStartsAt) {
		return ReserveTicketResult{}, domain.ErrSalesNotStarted
	}
	if tt.SalesEndsAt != nil && now.After(*tt.SalesEndsAt) {
		return ReserveTicketResult{}, domain.ErrSalesEnded
	}

	// 2. Per-user purchase limit enforcement (atomic under ticket_types FOR UPDATE lock).
	if tt.MaxPerUser != nil {
		var userOwnedCount int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM tickets
			WHERE ticket_type_id = $1 AND user_id = $2 AND status != 'cancelled'
		`, tt.ID, params.UserID).Scan(&userOwnedCount); err != nil {
			return ReserveTicketResult{}, fmt.Errorf("count user tickets for tier: %w", err)
		}
		if userOwnedCount >= *tt.MaxPerUser {
			return ReserveTicketResult{}, domain.ErrPerUserLimitReached
		}
	}

	// 3. Optional overall event capacity enforcement (atomic under event_capacities FOR UPDATE lock).
	if hasEventCap {
		var totalSold int
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(sold_count), 0)
			FROM ticket_types
			WHERE event_id = $1
		`, params.EventID).Scan(&totalSold); err != nil {
			return ReserveTicketResult{}, fmt.Errorf("sum event sold_count: %w", err)
		}
		if totalSold >= eventMaxCap {
			return ReserveTicketResult{}, domain.ErrEventCapacityReached
		}
	}

	if tt.SoldCount >= tt.Quota {
		return ReserveTicketResult{}, domain.ErrSoldOut
	}

	// 4. Optional promo code locking and validation (strict lock order: event_capacities -> ticket_types -> promo_codes).
	var promoCodeID *uuid.UUID
	discountMinor := int64(0)
	finalPriceMinor := tt.PriceMinor

	if promoCodeStr := strings.ToUpper(strings.TrimSpace(params.PromoCode)); promoCodeStr != "" {
		promoRow := tx.QueryRow(ctx, `
			SELECT id, event_id, code, discount_type, discount_value, max_uses, used_count, expires_at, is_active, created_at
			FROM promo_codes
			WHERE event_id = $1 AND code = $2
			FOR UPDATE
		`, params.EventID, promoCodeStr)

		promo, promoErr := scanPromoCode(promoRow)
		if promoErr != nil {
			if errors.Is(promoErr, pgx.ErrNoRows) {
				return ReserveTicketResult{}, domain.ErrPromoNotFound
			}
			return ReserveTicketResult{}, fmt.Errorf("lock promo code: %w", promoErr)
		}
		if !promo.IsActive {
			return ReserveTicketResult{}, domain.ErrPromoInactive
		}
		if promo.ExpiresAt != nil && now.After(*promo.ExpiresAt) {
			return ReserveTicketResult{}, domain.ErrPromoExpired
		}
		if promo.MaxUses != nil && promo.UsedCount >= *promo.MaxUses {
			return ReserveTicketResult{}, domain.ErrPromoQuotaExceeded
		}

		discountMinor, finalPriceMinor = domain.ComputeDiscount(tt.PriceMinor, promo.DiscountType, promo.DiscountValue)
		if _, err := tx.Exec(ctx, `
			UPDATE promo_codes
			SET used_count = used_count + 1
			WHERE id = $1
		`, promo.ID); err != nil {
			return ReserveTicketResult{}, fmt.Errorf("increment promo code used_count: %w", err)
		}
		idCopy := promo.ID
		promoCodeID = &idCopy
	}

	if _, err := tx.Exec(ctx, `
		UPDATE ticket_types
		SET sold_count = sold_count + 1, updated_at = NOW()
		WHERE id = $1
	`, tt.ID); err != nil {
		return ReserveTicketResult{}, fmt.Errorf("increment sold_count: %w", err)
	}
	tt.SoldCount++
	tt.Remaining = tt.Quota - tt.SoldCount

	ticketID := uuid.New()
	status := domain.TicketStatusPendingPayment
	var qrToken *string

	if finalPriceMinor == 0 {
		token, qrErr := params.GenerateQR(ticketID, params.EventID)
		if qrErr != nil {
			return ReserveTicketResult{}, fmt.Errorf("generate qr token: %w", qrErr)
		}
		status = domain.TicketStatusIssued
		qrToken = &token
	}

	paymentChannel := domain.PaymentChannelOnline
	if finalPriceMinor == 0 {
		paymentChannel = domain.PaymentChannelFree
	}

	insertRow := tx.QueryRow(ctx, `
		INSERT INTO tickets (
			id, event_id, ticket_type_id, user_id, idempotency_key,
			attendee_name, attendee_email, attendee_company, attendee_title,
			payment_id, payment_channel, promo_code_id, discount_minor, final_price_minor,
			status, qr_token
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULL, $10, $11, $12, $13, $14, $15)
		RETURNING id, event_id, ticket_type_id, user_id, idempotency_key,
		          attendee_name, attendee_email, attendee_company, attendee_title,
		          payment_id, payment_channel, issued_by_user_id,
		          promo_code_id, discount_minor, final_price_minor,
		          status, qr_token, checked_in_at,
		          cancelled_at, cancelled_by_user_id, cancellation_reason, refund_id,
		          created_at, updated_at
	`, ticketID, params.EventID, params.TicketTypeID, params.UserID, params.IdempotencyKey,
		params.AttendeeName, params.AttendeeEmail, params.AttendeeCompany, params.AttendeeTitle,
		string(paymentChannel), promoCodeID, discountMinor, finalPriceMinor, string(status), qrToken)

	ticket, err := scanTicket(insertRow)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			// Concurrent request won the unique idempotency_key race.
			if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
				return ReserveTicketResult{}, fmt.Errorf("rollback after unique conflict: %w", rbErr)
			}
			fetched, fetchErr := r.GetTicketByIdempotencyKey(ctx, params.IdempotencyKey)
			if fetchErr != nil {
				return ReserveTicketResult{}, fetchErr
			}
			if fetched.UserID != params.UserID {
				return ReserveTicketResult{}, domain.ErrIdempotencyConflict
			}
			return ReserveTicketResult{Ticket: fetched, AlreadyExists: true}, nil
		}
		return ReserveTicketResult{}, fmt.Errorf("insert ticket: %w", err)
	}
	ticket.TicketTypeName = tt.Name
	ticket.TicketTypePrice = tt.PriceMinor
	ticket.Currency = tt.Currency
	ticket.Section = tt.Section
	ticket.Perks = tt.Perks
	ticket.BadgeLabel = tt.BadgeLabel

	if err := tx.Commit(ctx); err != nil {
		return ReserveTicketResult{}, fmt.Errorf("commit reserve ticket tx: %w", err)
	}

	return ReserveTicketResult{
		Ticket:          ticket,
		TicketType:      tt,
		FinalPriceMinor: finalPriceMinor,
		AlreadyExists:   false,
	}, nil
}

func (r *PostgresTicketRepository) SetPaymentID(ctx context.Context, ticketID, paymentID uuid.UUID) (domain.Ticket, error) {
	row := r.pool.QueryRow(ctx, `
		UPDATE tickets t
		SET payment_id = $2, updated_at = NOW()
		FROM ticket_types tt
		WHERE t.id = $1 AND t.ticket_type_id = tt.id
		RETURNING t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		          t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		          t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		          t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		          t.status, t.qr_token, t.checked_in_at,
		          t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		          t.created_at, t.updated_at
	`, ticketID, paymentID)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("update ticket payment_id: %w", err)
	}
	return ticket, nil
}

func (r *PostgresTicketRepository) GetTicketByID(ctx context.Context, ticketID uuid.UUID) (domain.Ticket, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.id = $1
	`, ticketID)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("get ticket by id: %w", err)
	}
	return ticket, nil
}

func (r *PostgresTicketRepository) GetTicketByIdempotencyKey(ctx context.Context, key string) (domain.Ticket, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.idempotency_key = $1
	`, key)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("get ticket by idempotency key: %w", err)
	}
	return ticket, nil
}

func (r *PostgresTicketRepository) ListUserTickets(ctx context.Context, userID uuid.UUID) ([]domain.Ticket, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.user_id = $1
		ORDER BY t.created_at DESC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list user tickets: %w", err)
	}
	defer rows.Close()

	tickets := make([]domain.Ticket, 0)
	for rows.Next() {
		ticket, scanErr := scanTicketWithTypeMetadata(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan user ticket: %w", scanErr)
		}
		tickets = append(tickets, ticket)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user tickets: %w", err)
	}
	return tickets, nil
}

// MarkTicketIssued transitions a pending_payment ticket to issued and assigns its QR token atomically.
func (r *PostgresTicketRepository) MarkTicketIssued(
	ctx context.Context,
	ticketID uuid.UUID,
	generateQR func(ticketID, eventID uuid.UUID) (string, error),
) (domain.Ticket, bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Ticket{}, false, fmt.Errorf("begin mark issued tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	row := tx.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.id = $1
		FOR UPDATE OF t
	`, ticketID)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, false, domain.ErrNotFound
		}
		return domain.Ticket{}, false, fmt.Errorf("lock ticket for issuance: %w", err)
	}

	if ticket.Status == domain.TicketStatusIssued {
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return domain.Ticket{}, false, fmt.Errorf("commit idempotent issued tx: %w", commitErr)
		}
		return ticket, false, nil
	}

	if ticket.Status != domain.TicketStatusPendingPayment {
		return domain.Ticket{}, false, domain.ErrInvalidState
	}

	qrToken, err := generateQR(ticket.ID, ticket.EventID)
	if err != nil {
		return domain.Ticket{}, false, fmt.Errorf("generate qr token: %w", err)
	}

	updatedRow := tx.QueryRow(ctx, `
		UPDATE tickets
		SET status = $2, qr_token = $3, updated_at = NOW()
		WHERE id = $1
		RETURNING id, event_id, ticket_type_id, user_id, idempotency_key,
		          attendee_name, attendee_email, attendee_company, attendee_title,
		          payment_id, payment_channel, issued_by_user_id,
		          promo_code_id, discount_minor, final_price_minor,
		          status, qr_token, checked_in_at,
		          cancelled_at, cancelled_by_user_id, cancellation_reason, refund_id,
		          created_at, updated_at
	`, ticket.ID, string(domain.TicketStatusIssued), qrToken)

	updated, err := scanTicket(updatedRow)
	if err != nil {
		return domain.Ticket{}, false, fmt.Errorf("update ticket to issued: %w", err)
	}
	updated.TicketTypeName = ticket.TicketTypeName
	updated.TicketTypePrice = ticket.TicketTypePrice
	updated.Currency = ticket.Currency
	updated.Section = ticket.Section
	updated.Perks = ticket.Perks
	updated.BadgeLabel = ticket.BadgeLabel

	if err := tx.Commit(ctx); err != nil {
		return domain.Ticket{}, false, fmt.Errorf("commit mark issued tx: %w", err)
	}

	return updated, true, nil
}

// CancelTicketAndReleaseQuota transitions a pending_payment ticket to cancelled and decrements sold_count atomically.
func (r *PostgresTicketRepository) CancelTicketAndReleaseQuota(ctx context.Context, ticketID uuid.UUID) (domain.Ticket, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("begin cancel ticket tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	row := tx.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.id = $1
		FOR UPDATE OF t
	`, ticketID)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("lock ticket for cancellation: %w", err)
	}

	if ticket.Status == domain.TicketStatusCancelled {
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return domain.Ticket{}, fmt.Errorf("commit idempotent cancel tx: %w", commitErr)
		}
		return ticket, nil
	}

	if ticket.Status != domain.TicketStatusPendingPayment {
		return domain.Ticket{}, domain.ErrInvalidState
	}

	// Lock ticket_type row and decrement sold_count safely.
	if _, err := tx.Exec(ctx, `
		UPDATE ticket_types
		SET sold_count = GREATEST(0, sold_count - 1), updated_at = NOW()
		WHERE id = $1
	`, ticket.TicketTypeID); err != nil {
		return domain.Ticket{}, fmt.Errorf("release ticket quota: %w", err)
	}

	if ticket.PromoCodeID != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE promo_codes
			SET used_count = GREATEST(0, used_count - 1)
			WHERE id = $1
		`, *ticket.PromoCodeID); err != nil {
			return domain.Ticket{}, fmt.Errorf("release promo code usage: %w", err)
		}
	}

	updatedRow := tx.QueryRow(ctx, `
		UPDATE tickets
		SET status = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, event_id, ticket_type_id, user_id, idempotency_key,
		          attendee_name, attendee_email, attendee_company, attendee_title,
		          payment_id, payment_channel, issued_by_user_id,
		          promo_code_id, discount_minor, final_price_minor,
		          status, qr_token, checked_in_at,
		          cancelled_at, cancelled_by_user_id, cancellation_reason, refund_id,
		          created_at, updated_at
	`, ticket.ID, string(domain.TicketStatusCancelled))

	updated, err := scanTicket(updatedRow)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("update ticket to cancelled: %w", err)
	}
	updated.TicketTypeName = ticket.TicketTypeName
	updated.TicketTypePrice = ticket.TicketTypePrice
	updated.Currency = ticket.Currency
	updated.Section = ticket.Section
	updated.Perks = ticket.Perks
	updated.BadgeLabel = ticket.BadgeLabel

	if err := tx.Commit(ctx); err != nil {
		return domain.Ticket{}, fmt.Errorf("commit cancel ticket tx: %w", err)
	}
	return updated, nil
}

type CancelIssuedTicketParams struct {
	TicketID          uuid.UUID
	CancelledByUserID uuid.UUID
	Reason            *string
	RefundID          *string
}

// CancelIssuedTicket atomically cancels an issued ticket and releases tier & promo quotas
// while maintaining strict lock order: event_capacities -> ticket_types -> promo_codes -> tickets.
func (r *PostgresTicketRepository) CancelIssuedTicket(ctx context.Context, params CancelIssuedTicketParams) (domain.Ticket, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("begin cancel issued ticket tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	var eventID uuid.UUID
	var ticketTypeID uuid.UUID
	var promoCodeID *uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT event_id, ticket_type_id, promo_code_id
		FROM tickets
		WHERE id = $1
	`, params.TicketID).Scan(&eventID, &ticketTypeID, &promoCodeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("lookup ticket foreign keys for cancel: %w", err)
	}

	// Lock 1: event_capacities (optional row).
	var maxCapacity *int
	if capErr := tx.QueryRow(ctx, `
		SELECT max_capacity
		FROM event_capacities
		WHERE event_id = $1
		FOR UPDATE
	`, eventID).Scan(&maxCapacity); capErr != nil && !errors.Is(capErr, pgx.ErrNoRows) {
		return domain.Ticket{}, fmt.Errorf("lock event capacity for cancel: %w", capErr)
	}

	// Lock 2: ticket_types.
	var lockedTypeID uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT id
		FROM ticket_types
		WHERE id = $1
		FOR UPDATE
	`, ticketTypeID).Scan(&lockedTypeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("lock ticket type for cancel: %w", err)
	}

	// Lock 3: promo_codes (if a promo code was used on this ticket).
	if promoCodeID != nil {
		var lockedPromoID uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT id
			FROM promo_codes
			WHERE id = $1
			FOR UPDATE
		`, *promoCodeID).Scan(&lockedPromoID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, fmt.Errorf("lock promo code for cancel: %w", err)
		}
	}

	// Lock 4: tickets.
	row := tx.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.id = $1
		FOR UPDATE OF t
	`, params.TicketID)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("lock ticket for cancellation: %w", err)
	}

	switch ticket.Status {
	case domain.TicketStatusCancelled:
		return domain.Ticket{}, domain.ErrTicketAlreadyCancelled
	case domain.TicketStatusCheckedIn:
		return domain.Ticket{}, domain.ErrCannotCancelCheckedInTicket
	case domain.TicketStatusIssued:
		// proceed
	default:
		return domain.Ticket{}, domain.ErrInvalidState
	}

	if _, err := tx.Exec(ctx, `
		UPDATE ticket_types
		SET sold_count = GREATEST(sold_count - 1, 0), updated_at = NOW()
		WHERE id = $1
	`, ticket.TicketTypeID); err != nil {
		return domain.Ticket{}, fmt.Errorf("decrement ticket type sold_count: %w", err)
	}

	if ticket.PromoCodeID != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE promo_codes
			SET used_count = GREATEST(used_count - 1, 0)
			WHERE id = $1
		`, *ticket.PromoCodeID); err != nil {
			return domain.Ticket{}, fmt.Errorf("decrement promo code used_count: %w", err)
		}
	}

	updatedRow := tx.QueryRow(ctx, `
		UPDATE tickets
		SET status = $2,
		    cancelled_at = NOW(),
		    cancelled_by_user_id = $3,
		    cancellation_reason = $4,
		    refund_id = $5,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, event_id, ticket_type_id, user_id, idempotency_key,
		          attendee_name, attendee_email, attendee_company, attendee_title,
		          payment_id, payment_channel, issued_by_user_id,
		          promo_code_id, discount_minor, final_price_minor,
		          status, qr_token, checked_in_at,
		          cancelled_at, cancelled_by_user_id, cancellation_reason, refund_id,
		          created_at, updated_at
	`, ticket.ID, string(domain.TicketStatusCancelled), params.CancelledByUserID, params.Reason, params.RefundID)

	updated, err := scanTicket(updatedRow)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("update ticket to cancelled: %w", err)
	}
	updated.TicketTypeName = ticket.TicketTypeName
	updated.TicketTypePrice = ticket.TicketTypePrice
	updated.Currency = ticket.Currency
	updated.Section = ticket.Section
	updated.Perks = ticket.Perks
	updated.BadgeLabel = ticket.BadgeLabel

	if err := tx.Commit(ctx); err != nil {
		return domain.Ticket{}, fmt.Errorf("commit cancel issued ticket tx: %w", err)
	}
	return updated, nil
}

// CheckInByQRToken locks the ticket row, verifies event ownership and issued status,
// and atomically transitions it to checked_in using the current server timestamp.
func (r *PostgresTicketRepository) CheckInByQRToken(ctx context.Context, qrToken string, eventID uuid.UUID) (domain.CheckinBadge, error) {
	return r.CheckInByQRTokenAt(ctx, qrToken, eventID, nil)
}

// CheckInByQRTokenAt locks the ticket row, verifies event ownership and issued status,
// and atomically transitions it to checked_in using checkedInAt (or NOW() when nil).
func (r *PostgresTicketRepository) CheckInByQRTokenAt(ctx context.Context, qrToken string, eventID uuid.UUID, checkedInAt *time.Time) (domain.CheckinBadge, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.CheckinBadge{}, fmt.Errorf("begin checkin tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	row := tx.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.qr_token = $1
		FOR UPDATE OF t
	`, qrToken)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.CheckinBadge{}, domain.ErrNotFound
		}
		return domain.CheckinBadge{}, fmt.Errorf("lock ticket for checkin: %w", err)
	}

	if ticket.EventID != eventID {
		return domain.CheckinBadge{}, domain.ErrNotFound
	}

	if ticket.Status == domain.TicketStatusCheckedIn {
		return domain.CheckinBadge{}, domain.ErrAlreadyCheckedIn
	}

	if ticket.Status != domain.TicketStatusIssued {
		return domain.CheckinBadge{}, domain.ErrInvalidState
	}

	var persistedCheckedInAt time.Time
	if checkedInAt != nil {
		if err := tx.QueryRow(ctx, `
			UPDATE tickets
			SET status = $2, checked_in_at = $3, updated_at = NOW()
			WHERE id = $1
			RETURNING checked_in_at
		`, ticket.ID, string(domain.TicketStatusCheckedIn), checkedInAt.UTC()).Scan(&persistedCheckedInAt); err != nil {
			return domain.CheckinBadge{}, fmt.Errorf("update ticket checked_in with timestamp: %w", err)
		}
	} else {
		if err := tx.QueryRow(ctx, `
			UPDATE tickets
			SET status = $2, checked_in_at = NOW(), updated_at = NOW()
			WHERE id = $1
			RETURNING checked_in_at
		`, ticket.ID, string(domain.TicketStatusCheckedIn)).Scan(&persistedCheckedInAt); err != nil {
			return domain.CheckinBadge{}, fmt.Errorf("update ticket checked_in: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.CheckinBadge{}, fmt.Errorf("commit checkin tx: %w", err)
	}

	perks := ticket.Perks
	if perks == nil {
		perks = []string{}
	}

	return domain.CheckinBadge{
		TicketID:        ticket.ID,
		EventID:         ticket.EventID,
		AttendeeName:    ticket.AttendeeName,
		AttendeeEmail:   ticket.AttendeeEmail,
		AttendeeCompany: ticket.AttendeeCompany,
		AttendeeTitle:   ticket.AttendeeTitle,
		TicketTypeName:  ticket.TicketTypeName,
		Section:         ticket.Section,
		Perks:           perks,
		BadgeLabel:      ticket.BadgeLabel,
		CheckedInAt:     persistedCheckedInAt.UTC(),
	}, nil
}

// ListCheckinSnapshot returns all active (issued or checked_in) tickets for an event
// with the minimal fields needed for offline kiosk verification and badge printing.
func (r *PostgresTicketRepository) ListCheckinSnapshot(ctx context.Context, eventID uuid.UUID) ([]domain.CheckinSnapshotPass, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT t.id, t.qr_token, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, tt.name, tt.badge_label,
		       tt.section, tt.perks, t.status, t.checked_in_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.event_id = $1
		  AND t.status IN ('issued', 'checked_in')
		  AND t.qr_token IS NOT NULL
		ORDER BY t.created_at ASC
	`, eventID)
	if err != nil {
		return nil, fmt.Errorf("list checkin snapshot: %w", err)
	}
	defer rows.Close()

	passes := make([]domain.CheckinSnapshotPass, 0)
	for rows.Next() {
		var p domain.CheckinSnapshotPass
		var rawPerks []byte
		var status string
		if scanErr := rows.Scan(
			&p.TicketID,
			&p.QRToken,
			&p.AttendeeName,
			&p.AttendeeEmail,
			&p.AttendeeCompany,
			&p.AttendeeTitle,
			&p.TicketTypeName,
			&p.BadgeLabel,
			&p.Section,
			&rawPerks,
			&status,
			&p.CheckedInAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan checkin snapshot pass: %w", scanErr)
		}
		perks, perksErr := decodePerksJSON(rawPerks)
		if perksErr != nil {
			return nil, fmt.Errorf("decode checkin snapshot perks: %w", perksErr)
		}
		p.Perks = perks
		p.Status = domain.TicketStatus(status)
		passes = append(passes, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate checkin snapshot: %w", err)
	}

	return passes, nil
}

func (r *PostgresTicketRepository) ListDeskAttendees(ctx context.Context, params ListDeskAttendeesParams) ([]domain.DeskAttendee, error) {
	args := []any{params.EventID}
	clauses := []string{"t.event_id = $1"}

	if q := strings.TrimSpace(params.Query); q != "" {
		args = append(args, "%"+q+"%")
		idx := len(args)
		clauses = append(clauses, fmt.Sprintf(
			"(t.attendee_name ILIKE $%d OR t.attendee_email ILIKE $%d OR COALESCE(t.attendee_company, '') ILIKE $%d)",
			idx, idx, idx,
		))
	}

	if params.Status != nil {
		args = append(args, string(*params.Status))
		clauses = append(clauses, fmt.Sprintf("t.status = $%d", len(args)))
	}

	args = append(args, params.Limit)
	limitPlaceholder := fmt.Sprintf("$%d", len(args))

	query := fmt.Sprintf(`
		SELECT t.id, t.event_id, t.ticket_type_id,
		       t.attendee_name, t.attendee_email, t.attendee_company, t.attendee_title,
		       t.status, t.checked_in_at, t.qr_token,
		       tt.name, tt.badge_label, tt.section, t.payment_channel, t.created_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE %s
		ORDER BY t.created_at DESC
		LIMIT %s
	`, strings.Join(clauses, " AND "), limitPlaceholder)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list desk attendees: %w", err)
	}
	defer rows.Close()

	attendees := make([]domain.DeskAttendee, 0)
	for rows.Next() {
		var a domain.DeskAttendee
		var status string
		var channel string
		if err := rows.Scan(
			&a.TicketID,
			&a.EventID,
			&a.TicketTypeID,
			&a.AttendeeName,
			&a.AttendeeEmail,
			&a.AttendeeCompany,
			&a.AttendeeTitle,
			&status,
			&a.CheckedInAt,
			&a.QRToken,
			&a.TicketTypeName,
			&a.BadgeLabel,
			&a.Section,
			&channel,
			&a.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan desk attendee: %w", err)
		}
		a.Status = domain.TicketStatus(status)
		a.PaymentChannel = domain.PaymentChannel(channel)
		attendees = append(attendees, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate desk attendees: %w", err)
	}
	return attendees, nil
}

func (r *PostgresTicketRepository) UpdateDeskAttendee(ctx context.Context, params UpdateDeskAttendeeParams) (domain.Ticket, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("begin update desk attendee tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	row := tx.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.id = $1
		FOR UPDATE OF t
	`, params.TicketID)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("lock ticket for attendee update: %w", err)
	}

	if ticket.Status == domain.TicketStatusCancelled {
		return domain.Ticket{}, domain.ErrInvalidState
	}

	nextName := ticket.AttendeeName
	if params.AttendeeName != nil {
		nextName = *params.AttendeeName
	}
	nextCompany := ticket.AttendeeCompany
	if params.SetCompany {
		nextCompany = params.AttendeeCompany
	}
	nextTitle := ticket.AttendeeTitle
	if params.SetTitle {
		nextTitle = params.AttendeeTitle
	}

	updatedRow := tx.QueryRow(ctx, `
		UPDATE tickets
		SET attendee_name = $2, attendee_company = $3, attendee_title = $4, updated_at = NOW()
		WHERE id = $1
		RETURNING id, event_id, ticket_type_id, user_id, idempotency_key,
		          attendee_name, attendee_email, attendee_company, attendee_title,
		          payment_id, payment_channel, issued_by_user_id,
		          promo_code_id, discount_minor, final_price_minor,
		          status, qr_token, checked_in_at,
		          cancelled_at, cancelled_by_user_id, cancellation_reason, refund_id,
		          created_at, updated_at
	`, ticket.ID, nextName, nextCompany, nextTitle)

	updated, err := scanTicket(updatedRow)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("update ticket attendee profile: %w", err)
	}
	updated.TicketTypeName = ticket.TicketTypeName
	updated.TicketTypePrice = ticket.TicketTypePrice
	updated.Currency = ticket.Currency
	updated.Section = ticket.Section
	updated.Perks = ticket.Perks
	updated.BadgeLabel = ticket.BadgeLabel

	if err := tx.Commit(ctx); err != nil {
		return domain.Ticket{}, fmt.Errorf("commit update desk attendee tx: %w", err)
	}
	return updated, nil
}

// GetOrPrintDeskBadge loads the ticket for desk badge printing/reprinting.
// If markCheckedIn is true and the ticket is currently issued, it atomically marks it checked_in
// and returns markedNow=true, reprint=false. If already checked_in, it returns reprint=true.
func (r *PostgresTicketRepository) GetOrPrintDeskBadge(ctx context.Context, ticketID uuid.UUID, markCheckedIn bool) (domain.DeskBadge, bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.DeskBadge{}, false, fmt.Errorf("begin desk badge tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	row := tx.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.id = $1
		FOR UPDATE OF t
	`, ticketID)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.DeskBadge{}, false, domain.ErrNotFound
		}
		return domain.DeskBadge{}, false, fmt.Errorf("lock ticket for desk badge: %w", err)
	}

	if ticket.Status != domain.TicketStatusIssued && ticket.Status != domain.TicketStatusCheckedIn {
		return domain.DeskBadge{}, false, domain.ErrInvalidState
	}

	reprint := ticket.Status == domain.TicketStatusCheckedIn
	checkedInAt := ticket.CheckedInAt
	markedNow := false

	if ticket.Status == domain.TicketStatusIssued && markCheckedIn {
		var ts time.Time
		if err := tx.QueryRow(ctx, `
			UPDATE tickets
			SET status = $2, checked_in_at = NOW(), updated_at = NOW()
			WHERE id = $1
			RETURNING checked_in_at
		`, ticket.ID, string(domain.TicketStatusCheckedIn)).Scan(&ts); err != nil {
			return domain.DeskBadge{}, false, fmt.Errorf("mark desk badge checked_in: %w", err)
		}
		utc := ts.UTC()
		checkedInAt = &utc
		markedNow = true
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.DeskBadge{}, false, fmt.Errorf("commit desk badge tx: %w", err)
	}

	perks := ticket.Perks
	if perks == nil {
		perks = []string{}
	}

	return domain.DeskBadge{
		TicketID:        ticket.ID,
		EventID:         ticket.EventID,
		AttendeeName:    ticket.AttendeeName,
		AttendeeEmail:   ticket.AttendeeEmail,
		AttendeeCompany: ticket.AttendeeCompany,
		AttendeeTitle:   ticket.AttendeeTitle,
		TicketTypeName:  ticket.TicketTypeName,
		BadgeLabel:      ticket.BadgeLabel,
		Section:         ticket.Section,
		Perks:           perks,
		QRToken:         ticket.QRToken,
		CheckedInAt:     checkedInAt,
		PaymentChannel:  ticket.PaymentChannel,
		Reprint:         reprint,
	}, markedNow, nil
}

// CreateWalkInTicket atomically locks event capacity (if set) and ticket_types, validates payment_method
// against tier pricing, increments sold_count, and creates an issued or checked_in walk-in ticket.
func (r *PostgresTicketRepository) CreateWalkInTicket(ctx context.Context, params CreateWalkInTicketParams) (CreateWalkInTicketResult, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return CreateWalkInTicketResult{}, fmt.Errorf("begin walkin ticket tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	existing, err := getTicketByIdempotencyKeyTx(ctx, tx, params.IdempotencyKey)
	if err == nil {
		if existing.EventID != params.EventID {
			return CreateWalkInTicketResult{}, domain.ErrIdempotencyConflict
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return CreateWalkInTicketResult{}, fmt.Errorf("commit idempotent walkin lookup: %w", commitErr)
		}
		return CreateWalkInTicketResult{
			Ticket:        existing,
			Badge:         ticketToDeskBadge(existing, false),
			AlreadyExists: true,
		}, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return CreateWalkInTicketResult{}, err
	}

	// Lock event_capacities row first (if configured) to preserve strict lock hierarchy.
	var eventMaxCap int
	hasEventCap := false
	if err := tx.QueryRow(ctx, `
		SELECT max_capacity
		FROM event_capacities
		WHERE event_id = $1
		FOR UPDATE
	`, params.EventID).Scan(&eventMaxCap); err == nil {
		hasEventCap = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CreateWalkInTicketResult{}, fmt.Errorf("lock event capacity for walkin: %w", err)
	}

	row := tx.QueryRow(ctx, `
		SELECT id, event_id, name, price_minor, currency, quota, sold_count, is_active,
		       section, perks, badge_label, sales_starts_at, sales_ends_at, max_per_user,
		       created_at, updated_at
		FROM ticket_types
		WHERE id = $1 AND event_id = $2
		FOR UPDATE
	`, params.TicketTypeID, params.EventID)

	tt, err := scanTicketType(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CreateWalkInTicketResult{}, domain.ErrNotFound
		}
		return CreateWalkInTicketResult{}, fmt.Errorf("lock ticket type for walkin: %w", err)
	}

	if !tt.IsActive {
		return CreateWalkInTicketResult{}, domain.ErrTicketInactive
	}

	if tt.PriceMinor == 0 && params.PaymentMethod != domain.PaymentChannelFree {
		return CreateWalkInTicketResult{}, domain.ErrInvalidInput
	}
	if tt.PriceMinor > 0 && params.PaymentMethod != domain.PaymentChannelCash && params.PaymentMethod != domain.PaymentChannelPOS {
		return CreateWalkInTicketResult{}, domain.ErrInvalidInput
	}

	if hasEventCap {
		var totalSold int
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(sold_count), 0)
			FROM ticket_types
			WHERE event_id = $1
		`, params.EventID).Scan(&totalSold); err != nil {
			return CreateWalkInTicketResult{}, fmt.Errorf("sum event sold_count for walkin: %w", err)
		}
		if totalSold >= eventMaxCap {
			return CreateWalkInTicketResult{}, domain.ErrEventCapacityReached
		}
	}

	if tt.SoldCount >= tt.Quota {
		return CreateWalkInTicketResult{}, domain.ErrSoldOut
	}

	if _, err := tx.Exec(ctx, `
		UPDATE ticket_types
		SET sold_count = sold_count + 1, updated_at = NOW()
		WHERE id = $1
	`, tt.ID); err != nil {
		return CreateWalkInTicketResult{}, fmt.Errorf("increment sold_count for walkin: %w", err)
	}
	tt.SoldCount++
	tt.Remaining = tt.Quota - tt.SoldCount

	ticketID := uuid.New()
	qrToken, qrErr := params.GenerateQR(ticketID, params.EventID)
	if qrErr != nil {
		return CreateWalkInTicketResult{}, fmt.Errorf("generate qr token for walkin: %w", qrErr)
	}

	status := domain.TicketStatusIssued
	var checkedInAt *time.Time
	if params.MarkCheckedIn {
		status = domain.TicketStatusCheckedIn
		now := time.Now().UTC()
		checkedInAt = &now
	}

	insertRow := tx.QueryRow(ctx, `
		INSERT INTO tickets (
			id, event_id, ticket_type_id, user_id, idempotency_key,
			attendee_name, attendee_email, attendee_company, attendee_title,
			payment_id, payment_channel, issued_by_user_id, final_price_minor, status, qr_token, checked_in_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULL, $10, $11, $12, $13, $14, $15)
		RETURNING id, event_id, ticket_type_id, user_id, idempotency_key,
		          attendee_name, attendee_email, attendee_company, attendee_title,
		          payment_id, payment_channel, issued_by_user_id,
		          promo_code_id, discount_minor, final_price_minor,
		          status, qr_token, checked_in_at,
		          cancelled_at, cancelled_by_user_id, cancellation_reason, refund_id,
		          created_at, updated_at
	`, ticketID, params.EventID, params.TicketTypeID, params.OperatorUserID, params.IdempotencyKey,
		params.AttendeeName, params.AttendeeEmail, params.AttendeeCompany, params.AttendeeTitle,
		string(params.PaymentMethod), params.OperatorUserID, tt.PriceMinor, string(status), qrToken, checkedInAt)

	ticket, err := scanTicket(insertRow)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
				return CreateWalkInTicketResult{}, fmt.Errorf("rollback walkin unique conflict: %w", rbErr)
			}
			fetched, fetchErr := r.GetTicketByIdempotencyKey(ctx, params.IdempotencyKey)
			if fetchErr != nil {
				return CreateWalkInTicketResult{}, fetchErr
			}
			if fetched.EventID != params.EventID {
				return CreateWalkInTicketResult{}, domain.ErrIdempotencyConflict
			}
			return CreateWalkInTicketResult{
				Ticket:        fetched,
				Badge:         ticketToDeskBadge(fetched, false),
				AlreadyExists: true,
			}, nil
		}
		return CreateWalkInTicketResult{}, fmt.Errorf("insert walkin ticket: %w", err)
	}

	ticket.TicketTypeName = tt.Name
	ticket.TicketTypePrice = tt.PriceMinor
	ticket.Currency = tt.Currency
	ticket.Section = tt.Section
	ticket.Perks = tt.Perks
	ticket.BadgeLabel = tt.BadgeLabel

	if err := tx.Commit(ctx); err != nil {
		return CreateWalkInTicketResult{}, fmt.Errorf("commit walkin ticket tx: %w", err)
	}

	return CreateWalkInTicketResult{
		Ticket:        ticket,
		TicketType:    tt,
		Badge:         ticketToDeskBadge(ticket, false),
		AlreadyExists: false,
	}, nil
}

// IssueExhibitorPass atomically finds or creates a complimentary system ticket_type for the event
// and idempotently issues a free QR ticket for an exhibitor staff member or guest invitee.
func (r *PostgresTicketRepository) IssueExhibitorPass(ctx context.Context, params IssueExhibitorPassParams) (IssueExhibitorPassResult, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return IssueExhibitorPassResult{}, fmt.Errorf("begin exhibitor pass tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	existing, err := getTicketByIdempotencyKeyTx(ctx, tx, params.IdempotencyKey)
	if err == nil {
		if existing.EventID != params.EventID {
			return IssueExhibitorPassResult{}, domain.ErrIdempotencyConflict
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return IssueExhibitorPassResult{}, fmt.Errorf("commit idempotent exhibitor pass lookup: %w", commitErr)
		}
		return IssueExhibitorPassResult{
			Ticket:        existing,
			AlreadyExists: true,
		}, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return IssueExhibitorPassResult{}, err
	}

	// Serialize system ticket_type find-or-create per (event_id, ticket_type_name).
	lockKey := params.EventID.String() + ":" + params.TicketTypeName
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, lockKey); err != nil {
		return IssueExhibitorPassResult{}, fmt.Errorf("acquire system ticket_type advisory lock: %w", err)
	}

	row := tx.QueryRow(ctx, `
		SELECT id, event_id, name, price_minor, currency, quota, sold_count, is_active,
		       section, perks, badge_label, sales_starts_at, sales_ends_at, max_per_user,
		       created_at, updated_at
		FROM ticket_types
		WHERE event_id = $1 AND name = $2
		ORDER BY created_at ASC
		LIMIT 1
		FOR UPDATE
	`, params.EventID, params.TicketTypeName)

	tt, err := scanTicketType(row)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return IssueExhibitorPassResult{}, fmt.Errorf("find system exhibitor ticket type: %w", err)
		}

		badgeLabel := params.BadgeLabel
		createdRow := tx.QueryRow(ctx, `
			INSERT INTO ticket_types (
				id, event_id, name, price_minor, currency, quota, sold_count, is_active,
				section, perks, badge_label
			)
			VALUES ($1, $2, $3, 0, 'TRY', 100000, 0, FALSE, NULL, '[]'::jsonb, $4)
			RETURNING id, event_id, name, price_minor, currency, quota, sold_count, is_active,
			          section, perks, badge_label, sales_starts_at, sales_ends_at, max_per_user,
			          created_at, updated_at
		`, uuid.New(), params.EventID, params.TicketTypeName, &badgeLabel)

		tt, err = scanTicketType(createdRow)
		if err != nil {
			return IssueExhibitorPassResult{}, fmt.Errorf("create system exhibitor ticket type: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE ticket_types
		SET sold_count = sold_count + 1,
		    quota = GREATEST(quota, sold_count + 1),
		    updated_at = NOW()
		WHERE id = $1
	`, tt.ID); err != nil {
		return IssueExhibitorPassResult{}, fmt.Errorf("increment system exhibitor pass sold_count: %w", err)
	}

	ticketID := uuid.New()
	qrToken, qrErr := params.GenerateQR(ticketID, params.EventID)
	if qrErr != nil {
		return IssueExhibitorPassResult{}, fmt.Errorf("generate qr token for exhibitor pass: %w", qrErr)
	}

	insertRow := tx.QueryRow(ctx, `
		INSERT INTO tickets (
			id, event_id, ticket_type_id, user_id, idempotency_key,
			attendee_name, attendee_email, attendee_company, attendee_title,
			payment_id, payment_channel, issued_by_user_id, final_price_minor, status, qr_token, checked_in_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULL, $10, $11, 0, $12, $13, NULL)
		RETURNING id, event_id, ticket_type_id, user_id, idempotency_key,
		          attendee_name, attendee_email, attendee_company, attendee_title,
		          payment_id, payment_channel, issued_by_user_id,
		          promo_code_id, discount_minor, final_price_minor,
		          status, qr_token, checked_in_at,
		          cancelled_at, cancelled_by_user_id, cancellation_reason, refund_id,
		          created_at, updated_at
	`, ticketID, params.EventID, tt.ID, params.ExhibitorID, params.IdempotencyKey,
		params.AttendeeName, params.AttendeeEmail, params.AttendeeCompany, params.AttendeeTitle,
		string(domain.PaymentChannelFree), params.ExhibitorID, string(domain.TicketStatusIssued), qrToken)

	ticket, err := scanTicket(insertRow)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
				return IssueExhibitorPassResult{}, fmt.Errorf("rollback exhibitor pass unique conflict: %w", rbErr)
			}
			fetched, fetchErr := r.GetTicketByIDOrIdempotency(ctx, params.IdempotencyKey)
			if fetchErr != nil {
				return IssueExhibitorPassResult{}, fetchErr
			}
			if fetched.EventID != params.EventID {
				return IssueExhibitorPassResult{}, domain.ErrIdempotencyConflict
			}
			return IssueExhibitorPassResult{
				Ticket:        fetched,
				AlreadyExists: true,
			}, nil
		}
		return IssueExhibitorPassResult{}, fmt.Errorf("insert exhibitor pass ticket: %w", err)
	}

	ticket.TicketTypeName = tt.Name
	ticket.TicketTypePrice = tt.PriceMinor
	ticket.Currency = tt.Currency
	ticket.Section = tt.Section
	ticket.Perks = tt.Perks
	ticket.BadgeLabel = tt.BadgeLabel

	if err := tx.Commit(ctx); err != nil {
		return IssueExhibitorPassResult{}, fmt.Errorf("commit exhibitor pass tx: %w", err)
	}

	return IssueExhibitorPassResult{
		Ticket:        ticket,
		AlreadyExists: false,
	}, nil
}

func (r *PostgresTicketRepository) GetTicketByIDOrIdempotency(ctx context.Context, key string) (domain.Ticket, error) {
	return r.GetTicketByIdempotencyKey(ctx, key)
}

func ticketToDeskBadge(ticket domain.Ticket, reprint bool) domain.DeskBadge {
	perks := ticket.Perks
	if perks == nil {
		perks = []string{}
	}
	return domain.DeskBadge{
		TicketID:        ticket.ID,
		EventID:         ticket.EventID,
		AttendeeName:    ticket.AttendeeName,
		AttendeeEmail:   ticket.AttendeeEmail,
		AttendeeCompany: ticket.AttendeeCompany,
		AttendeeTitle:   ticket.AttendeeTitle,
		TicketTypeName:  ticket.TicketTypeName,
		BadgeLabel:      ticket.BadgeLabel,
		Section:         ticket.Section,
		Perks:           perks,
		QRToken:         ticket.QRToken,
		CheckedInAt:     ticket.CheckedInAt,
		PaymentChannel:  ticket.PaymentChannel,
		Reprint:         reprint,
	}
}

func getTicketByIdempotencyKeyTx(ctx context.Context, tx pgx.Tx, key string) (domain.Ticket, error) {
	row := tx.QueryRow(ctx, `
		SELECT t.id, t.event_id, t.ticket_type_id, tt.name, tt.price_minor, tt.currency, tt.section, tt.perks, tt.badge_label,
		       t.user_id, t.idempotency_key, t.attendee_name, t.attendee_email,
		       t.attendee_company, t.attendee_title, t.payment_id, t.payment_channel,
		       t.issued_by_user_id, t.promo_code_id, t.discount_minor, t.final_price_minor,
		       t.status, t.qr_token, t.checked_in_at,
		       t.cancelled_at, t.cancelled_by_user_id, t.cancellation_reason, t.refund_id,
		       t.created_at, t.updated_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.idempotency_key = $1
	`, key)

	ticket, err := scanTicketWithTypeMetadata(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, fmt.Errorf("lookup idempotency key: %w", err)
	}
	return ticket, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func decodePerksJSON(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return []string{}, nil
	}
	var perks []string
	if err := json.Unmarshal(raw, &perks); err != nil {
		return nil, fmt.Errorf("unmarshal perks jsonb: %w", err)
	}
	if perks == nil {
		return []string{}, nil
	}
	return perks, nil
}

func scanTicketType(row rowScanner) (domain.TicketType, error) {
	var tt domain.TicketType
	var rawPerks []byte
	if err := row.Scan(
		&tt.ID,
		&tt.EventID,
		&tt.Name,
		&tt.PriceMinor,
		&tt.Currency,
		&tt.Quota,
		&tt.SoldCount,
		&tt.IsActive,
		&tt.Section,
		&rawPerks,
		&tt.BadgeLabel,
		&tt.SalesStartsAt,
		&tt.SalesEndsAt,
		&tt.MaxPerUser,
		&tt.CreatedAt,
		&tt.UpdatedAt,
	); err != nil {
		return domain.TicketType{}, err
	}
	perks, err := decodePerksJSON(rawPerks)
	if err != nil {
		return domain.TicketType{}, err
	}
	tt.Perks = perks
	tt.Remaining = max(0, tt.Quota-tt.SoldCount)
	return tt, nil
}

func scanPromoCode(row rowScanner) (domain.PromoCode, error) {
	var p domain.PromoCode
	var discountType string
	if err := row.Scan(
		&p.ID,
		&p.EventID,
		&p.Code,
		&discountType,
		&p.DiscountValue,
		&p.MaxUses,
		&p.UsedCount,
		&p.ExpiresAt,
		&p.IsActive,
		&p.CreatedAt,
	); err != nil {
		return domain.PromoCode{}, err
	}
	p.DiscountType = domain.DiscountType(discountType)
	return p, nil
}

func scanTicket(row rowScanner) (domain.Ticket, error) {
	var t domain.Ticket
	var status string
	var channel string
	if err := row.Scan(
		&t.ID,
		&t.EventID,
		&t.TicketTypeID,
		&t.UserID,
		&t.IdempotencyKey,
		&t.AttendeeName,
		&t.AttendeeEmail,
		&t.AttendeeCompany,
		&t.AttendeeTitle,
		&t.PaymentID,
		&channel,
		&t.IssuedByUserID,
		&t.PromoCodeID,
		&t.DiscountMinor,
		&t.FinalPriceMinor,
		&status,
		&t.QRToken,
		&t.CheckedInAt,
		&t.CancelledAt,
		&t.CancelledByUserID,
		&t.CancellationReason,
		&t.RefundID,
		&t.CreatedAt,
		&t.UpdatedAt,
	); err != nil {
		return domain.Ticket{}, err
	}
	t.PaymentChannel = domain.PaymentChannel(channel)
	t.Status = domain.TicketStatus(status)
	t.Perks = []string{}
	return t, nil
}

func scanTicketWithTypeMetadata(row rowScanner) (domain.Ticket, error) {
	var t domain.Ticket
	var status string
	var channel string
	var rawPerks []byte
	if err := row.Scan(
		&t.ID,
		&t.EventID,
		&t.TicketTypeID,
		&t.TicketTypeName,
		&t.TicketTypePrice,
		&t.Currency,
		&t.Section,
		&rawPerks,
		&t.BadgeLabel,
		&t.UserID,
		&t.IdempotencyKey,
		&t.AttendeeName,
		&t.AttendeeEmail,
		&t.AttendeeCompany,
		&t.AttendeeTitle,
		&t.PaymentID,
		&channel,
		&t.IssuedByUserID,
		&t.PromoCodeID,
		&t.DiscountMinor,
		&t.FinalPriceMinor,
		&status,
		&t.QRToken,
		&t.CheckedInAt,
		&t.CancelledAt,
		&t.CancelledByUserID,
		&t.CancellationReason,
		&t.RefundID,
		&t.CreatedAt,
		&t.UpdatedAt,
	); err != nil {
		return domain.Ticket{}, err
	}
	perks, err := decodePerksJSON(rawPerks)
	if err != nil {
		return domain.Ticket{}, err
	}
	t.Perks = perks
	t.PaymentChannel = domain.PaymentChannel(channel)
	t.Status = domain.TicketStatus(status)
	return t, nil
}

func rollbackTx(ctx context.Context, tx pgx.Tx) {
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		return
	}
}

type JoinWaitlistParams struct {
	TicketTypeID  uuid.UUID
	UserID        uuid.UUID
	AttendeeName  string
	AttendeeEmail string
}

// JoinWaitlist verifies that the ticket tier is sold out, inserts a waiting entry
// atomically, and computes the 1-based FIFO position.
func (r *PostgresTicketRepository) JoinWaitlist(ctx context.Context, params JoinWaitlistParams) (domain.WaitlistEntry, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.WaitlistEntry{}, fmt.Errorf("begin join waitlist tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	var eventID uuid.UUID
	var tierName string
	var quota int
	var soldCount int
	var isActive bool
	if err := tx.QueryRow(ctx, `
		SELECT event_id, name, quota, sold_count, is_active
		FROM ticket_types
		WHERE id = $1
		FOR UPDATE
	`, params.TicketTypeID).Scan(&eventID, &tierName, &quota, &soldCount, &isActive); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.WaitlistEntry{}, domain.ErrNotFound
		}
		return domain.WaitlistEntry{}, fmt.Errorf("lock ticket type for waitlist: %w", err)
	}

	if !isActive {
		return domain.WaitlistEntry{}, domain.ErrTicketInactive
	}
	if soldCount < quota {
		return domain.WaitlistEntry{}, domain.ErrTierNotSoldOut
	}

	var entry domain.WaitlistEntry
	var status string
	if err := tx.QueryRow(ctx, `
		INSERT INTO waitlist_entries (
			event_id, ticket_type_id, user_id, attendee_name, attendee_email, status
		)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, event_id, ticket_type_id, user_id, attendee_name, attendee_email, status, notified_at, created_at
	`, eventID, params.TicketTypeID, params.UserID, params.AttendeeName, params.AttendeeEmail, string(domain.WaitlistStatusWaiting)).Scan(
		&entry.ID,
		&entry.EventID,
		&entry.TicketTypeID,
		&entry.UserID,
		&entry.AttendeeName,
		&entry.AttendeeEmail,
		&status,
		&entry.NotifiedAt,
		&entry.CreatedAt,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.WaitlistEntry{}, domain.ErrAlreadyOnWaitlist
		}
		return domain.WaitlistEntry{}, fmt.Errorf("insert waitlist entry: %w", err)
	}
	entry.Status = domain.WaitlistStatus(status)
	entry.TicketTypeName = tierName

	var position int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM waitlist_entries
		WHERE ticket_type_id = $1
		  AND status = 'waiting'
		  AND (created_at < $2 OR (created_at = $2 AND id <= $3))
	`, entry.TicketTypeID, entry.CreatedAt, entry.ID).Scan(&position); err != nil {
		return domain.WaitlistEntry{}, fmt.Errorf("compute waitlist position: %w", err)
	}
	entry.Position = &position

	if err := tx.Commit(ctx); err != nil {
		return domain.WaitlistEntry{}, fmt.Errorf("commit join waitlist tx: %w", err)
	}
	return entry, nil
}

func (r *PostgresTicketRepository) LeaveWaitlist(ctx context.Context, ticketTypeID, userID uuid.UUID) (domain.WaitlistEntry, error) {
	var entry domain.WaitlistEntry
	var status string
	if err := r.pool.QueryRow(ctx, `
		UPDATE waitlist_entries w
		SET status = $3
		FROM ticket_types tt
		WHERE w.ticket_type_id = $1
		  AND w.user_id = $2
		  AND w.status = $4
		  AND tt.id = w.ticket_type_id
		RETURNING w.id, w.event_id, w.ticket_type_id, tt.name, w.user_id,
		          w.attendee_name, w.attendee_email, w.status, w.notified_at, w.created_at
	`, ticketTypeID, userID, string(domain.WaitlistStatusCancelled), string(domain.WaitlistStatusWaiting)).Scan(
		&entry.ID,
		&entry.EventID,
		&entry.TicketTypeID,
		&entry.TicketTypeName,
		&entry.UserID,
		&entry.AttendeeName,
		&entry.AttendeeEmail,
		&status,
		&entry.NotifiedAt,
		&entry.CreatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.WaitlistEntry{}, domain.ErrNotFound
		}
		return domain.WaitlistEntry{}, fmt.Errorf("leave waitlist: %w", err)
	}
	entry.Status = domain.WaitlistStatus(status)
	return entry, nil
}

func (r *PostgresTicketRepository) ListMyWaitlist(ctx context.Context, userID uuid.UUID) ([]domain.WaitlistEntry, error) {
	rows, err := r.pool.Query(ctx, `
		WITH ranked AS (
			SELECT id,
			       ROW_NUMBER() OVER (PARTITION BY ticket_type_id ORDER BY created_at ASC, id ASC) AS pos
			FROM waitlist_entries
			WHERE status = 'waiting'
		)
		SELECT w.id, w.event_id, w.ticket_type_id, tt.name, w.user_id,
		       w.attendee_name, w.attendee_email, w.status, r.pos, w.notified_at, w.created_at
		FROM waitlist_entries w
		JOIN ticket_types tt ON tt.id = w.ticket_type_id
		LEFT JOIN ranked r ON r.id = w.id
		WHERE w.user_id = $1
		  AND w.status IN ('waiting', 'notified')
		ORDER BY w.created_at DESC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list my waitlist: %w", err)
	}
	defer rows.Close()

	return scanWaitlistEntries(rows)
}

func (r *PostgresTicketRepository) ListEventWaitlist(ctx context.Context, eventID uuid.UUID) ([]domain.WaitlistEntry, error) {
	rows, err := r.pool.Query(ctx, `
		WITH ranked AS (
			SELECT id,
			       ROW_NUMBER() OVER (PARTITION BY ticket_type_id ORDER BY created_at ASC, id ASC) AS pos
			FROM waitlist_entries
			WHERE event_id = $1 AND status = 'waiting'
		)
		SELECT w.id, w.event_id, w.ticket_type_id, tt.name, w.user_id,
		       w.attendee_name, w.attendee_email, w.status, r.pos, w.notified_at, w.created_at
		FROM waitlist_entries w
		JOIN ticket_types tt ON tt.id = w.ticket_type_id
		LEFT JOIN ranked r ON r.id = w.id
		WHERE w.event_id = $1
		ORDER BY w.ticket_type_id ASC, w.created_at ASC, w.id ASC
	`, eventID)
	if err != nil {
		return nil, fmt.Errorf("list event waitlist: %w", err)
	}
	defer rows.Close()

	return scanWaitlistEntries(rows)
}

// ClaimNextWaitlistEntry atomically claims the oldest waiting entry for a tier using
// FOR UPDATE SKIP LOCKED and transitions it to notified. Returns (nil, nil) if none waiting.
func (r *PostgresTicketRepository) ClaimNextWaitlistEntry(ctx context.Context, ticketTypeID uuid.UUID) (*domain.WaitlistEntry, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin claim waitlist tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	var entry domain.WaitlistEntry
	var status string
	if err := tx.QueryRow(ctx, `
		SELECT w.id, w.event_id, w.ticket_type_id, tt.name, w.user_id,
		       w.attendee_name, w.attendee_email, w.status, w.notified_at, w.created_at
		FROM waitlist_entries w
		JOIN ticket_types tt ON tt.id = w.ticket_type_id
		WHERE w.ticket_type_id = $1
		  AND w.status = 'waiting'
		ORDER BY w.created_at ASC, w.id ASC
		FOR UPDATE OF w SKIP LOCKED
		LIMIT 1
	`, ticketTypeID).Scan(
		&entry.ID,
		&entry.EventID,
		&entry.TicketTypeID,
		&entry.TicketTypeName,
		&entry.UserID,
		&entry.AttendeeName,
		&entry.AttendeeEmail,
		&status,
		&entry.NotifiedAt,
		&entry.CreatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return nil, fmt.Errorf("commit empty claim waitlist tx: %w", commitErr)
			}
			return nil, nil
		}
		return nil, fmt.Errorf("claim next waitlist entry: %w", err)
	}

	var notifiedAt time.Time
	if err := tx.QueryRow(ctx, `
		UPDATE waitlist_entries
		SET status = $2, notified_at = NOW()
		WHERE id = $1
		RETURNING notified_at
	`, entry.ID, string(domain.WaitlistStatusNotified)).Scan(&notifiedAt); err != nil {
		return nil, fmt.Errorf("mark waitlist entry notified: %w", err)
	}
	entry.Status = domain.WaitlistStatusNotified
	entry.NotifiedAt = &notifiedAt

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit claim waitlist tx: %w", err)
	}
	return &entry, nil
}

func scanWaitlistEntries(rows pgx.Rows) ([]domain.WaitlistEntry, error) {
	entries := make([]domain.WaitlistEntry, 0)
	for rows.Next() {
		var e domain.WaitlistEntry
		var status string
		var pos *int
		if err := rows.Scan(
			&e.ID,
			&e.EventID,
			&e.TicketTypeID,
			&e.TicketTypeName,
			&e.UserID,
			&e.AttendeeName,
			&e.AttendeeEmail,
			&status,
			&pos,
			&e.NotifiedAt,
			&e.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan waitlist entry: %w", err)
		}
		e.Status = domain.WaitlistStatus(status)
		e.Position = pos
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate waitlist entries: %w", err)
	}
	return entries, nil
}

type ExportEventAttendeesParams struct {
	EventID        uuid.UUID
	Status         *domain.TicketStatus
	TicketTypeID   *uuid.UUID
	PaymentChannel *domain.PaymentChannel
	Query          string
}

func (r *PostgresTicketRepository) GetEventSummary(ctx context.Context, eventID uuid.UUID) (domain.EventSummaryReport, error) {
	report := domain.EventSummaryReport{
		EventID:  eventID,
		Currency: "TRY",
		Tiers:    make([]domain.TierSummaryItem, 0),
	}

	// 1. Overview ticket metrics & financial totals (active tickets = issued or checked_in).
	if err := r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE t.status IN ('issued', 'checked_in'))::int AS total_active,
			COUNT(*) FILTER (WHERE t.status = 'checked_in')::int AS total_checked_in,
			COUNT(*) FILTER (WHERE t.status = 'cancelled')::int AS total_cancelled,
			COALESCE(SUM(t.discount_minor) FILTER (WHERE t.status IN ('issued', 'checked_in')), 0)::bigint AS total_discount_minor,
			COALESCE(SUM(
				COALESCE(
					t.final_price_minor,
					CASE WHEN t.payment_channel = 'free' THEN 0 ELSE GREATEST(tt.price_minor - t.discount_minor, 0) END
				)
			) FILTER (WHERE t.status IN ('issued', 'checked_in')), 0)::bigint AS net_revenue_minor
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.event_id = $1
	`, eventID).Scan(
		&report.TotalActiveTickets,
		&report.TotalCheckedIn,
		&report.TotalCancelled,
		&report.TotalDiscountMinor,
		&report.NetRevenueMinor,
	); err != nil {
		return domain.EventSummaryReport{}, fmt.Errorf("query event summary overview: %w", err)
	}
	report.GrossRevenueMinor = report.NetRevenueMinor + report.TotalDiscountMinor
	if report.TotalActiveTickets > 0 {
		report.CheckInRate = math.Round((float64(report.TotalCheckedIn)/float64(report.TotalActiveTickets))*10000) / 100
	}

	// 2. Waitlist waiting count.
	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int
		FROM waitlist_entries
		WHERE event_id = $1 AND status = 'waiting'
	`, eventID).Scan(&report.WaitlistWaitingCount); err != nil {
		return domain.EventSummaryReport{}, fmt.Errorf("query waitlist waiting count: %w", err)
	}

	// 3. Breakdown by ticket tier.
	tierRows, err := r.pool.Query(ctx, `
		SELECT
			tt.id,
			tt.name,
			tt.badge_label,
			tt.section,
			tt.quota,
			tt.sold_count,
			COUNT(t.id) FILTER (WHERE t.status = 'checked_in')::int AS checked_in_count,
			COUNT(t.id) FILTER (WHERE t.status = 'cancelled')::int AS cancelled_count,
			COALESCE(SUM(
				COALESCE(
					t.final_price_minor,
					CASE WHEN t.payment_channel = 'free' THEN 0 ELSE GREATEST(tt.price_minor - t.discount_minor, 0) END
				)
			) FILTER (WHERE t.status IN ('issued', 'checked_in')), 0)::bigint AS net_revenue_minor,
			tt.currency
		FROM ticket_types tt
		LEFT JOIN tickets t ON t.ticket_type_id = tt.id
		WHERE tt.event_id = $1
		GROUP BY tt.id, tt.name, tt.badge_label, tt.section, tt.quota, tt.sold_count, tt.currency, tt.created_at
		ORDER BY tt.created_at ASC
	`, eventID)
	if err != nil {
		return domain.EventSummaryReport{}, fmt.Errorf("query event summary tiers: %w", err)
	}
	defer tierRows.Close()

	for tierRows.Next() {
		var item domain.TierSummaryItem
		if scanErr := tierRows.Scan(
			&item.TicketTypeID,
			&item.Name,
			&item.BadgeLabel,
			&item.Section,
			&item.Quota,
			&item.SoldCount,
			&item.CheckedInCount,
			&item.CancelledCount,
			&item.NetRevenueMinor,
			&item.Currency,
		); scanErr != nil {
			return domain.EventSummaryReport{}, fmt.Errorf("scan tier summary row: %w", scanErr)
		}
		if len(report.Tiers) == 0 && item.Currency != "" {
			report.Currency = item.Currency
		}
		report.Tiers = append(report.Tiers, item)
	}
	if err := tierRows.Err(); err != nil {
		return domain.EventSummaryReport{}, fmt.Errorf("iterate tier summary rows: %w", err)
	}

	// 4. Breakdown by payment channel (active non-cancelled tickets).
	chRows, err := r.pool.Query(ctx, `
		SELECT
			t.payment_channel,
			COUNT(*)::int AS cnt,
			COALESCE(SUM(
				COALESCE(
					t.final_price_minor,
					CASE WHEN t.payment_channel = 'free' THEN 0 ELSE GREATEST(tt.price_minor - t.discount_minor, 0) END
				)
			), 0)::bigint AS net_revenue_minor
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE t.event_id = $1
		  AND t.status IN ('issued', 'checked_in')
		GROUP BY t.payment_channel
	`, eventID)
	if err != nil {
		return domain.EventSummaryReport{}, fmt.Errorf("query payment channel summary: %w", err)
	}
	defer chRows.Close()

	byChannel := make(map[domain.PaymentChannel]domain.PaymentChannelSummaryItem, 4)
	for chRows.Next() {
		var rawChannel string
		var count int
		var netMinor int64
		if scanErr := chRows.Scan(&rawChannel, &count, &netMinor); scanErr != nil {
			return domain.EventSummaryReport{}, fmt.Errorf("scan payment channel summary: %w", scanErr)
		}
		ch := domain.PaymentChannel(rawChannel)
		byChannel[ch] = domain.PaymentChannelSummaryItem{
			Channel:         ch,
			Count:           count,
			NetRevenueMinor: netMinor,
		}
	}
	if err := chRows.Err(); err != nil {
		return domain.EventSummaryReport{}, fmt.Errorf("iterate payment channel summary: %w", err)
	}

	canonicalChannels := []domain.PaymentChannel{
		domain.PaymentChannelOnline,
		domain.PaymentChannelCash,
		domain.PaymentChannelPOS,
		domain.PaymentChannelFree,
	}
	report.PaymentChannels = make([]domain.PaymentChannelSummaryItem, 0, len(canonicalChannels))
	for _, ch := range canonicalChannels {
		if item, ok := byChannel[ch]; ok {
			report.PaymentChannels = append(report.PaymentChannels, item)
		} else {
			report.PaymentChannels = append(report.PaymentChannels, domain.PaymentChannelSummaryItem{
				Channel:         ch,
				Count:           0,
				NetRevenueMinor: 0,
			})
		}
	}

	return report, nil
}

func (r *PostgresTicketRepository) ListEventAttendeesForExport(ctx context.Context, params ExportEventAttendeesParams) ([]domain.AttendeeExportRow, error) {
	args := []any{params.EventID}
	clauses := []string{"t.event_id = $1"}

	if params.Status != nil {
		args = append(args, string(*params.Status))
		clauses = append(clauses, fmt.Sprintf("t.status = $%d", len(args)))
	}
	if params.TicketTypeID != nil {
		args = append(args, *params.TicketTypeID)
		clauses = append(clauses, fmt.Sprintf("t.ticket_type_id = $%d", len(args)))
	}
	if params.PaymentChannel != nil {
		args = append(args, string(*params.PaymentChannel))
		clauses = append(clauses, fmt.Sprintf("t.payment_channel = $%d", len(args)))
	}
	if q := strings.TrimSpace(params.Query); q != "" {
		args = append(args, "%"+q+"%")
		idx := len(args)
		clauses = append(clauses, fmt.Sprintf(
			"(t.attendee_name ILIKE $%d OR t.attendee_email ILIKE $%d OR COALESCE(t.attendee_company, '') ILIKE $%d)",
			idx, idx, idx,
		))
	}

	query := fmt.Sprintf(`
		SELECT
			t.id,
			t.attendee_name,
			t.attendee_email,
			t.attendee_company,
			t.attendee_title,
			tt.name,
			tt.badge_label,
			tt.section,
			t.status,
			t.payment_channel,
			t.discount_minor,
			COALESCE(
				t.final_price_minor,
				CASE WHEN t.payment_channel = 'free' THEN 0 ELSE GREATEST(tt.price_minor - t.discount_minor, 0) END
			)::bigint AS final_price_minor,
			tt.currency,
			t.checked_in_at,
			t.created_at
		FROM tickets t
		JOIN ticket_types tt ON tt.id = t.ticket_type_id
		WHERE %s
		ORDER BY t.created_at DESC, t.id ASC
	`, strings.Join(clauses, " AND "))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list attendees for export: %w", err)
	}
	defer rows.Close()

	out := make([]domain.AttendeeExportRow, 0)
	for rows.Next() {
		var row domain.AttendeeExportRow
		var status string
		var channel string
		if scanErr := rows.Scan(
			&row.TicketID,
			&row.AttendeeName,
			&row.AttendeeEmail,
			&row.AttendeeCompany,
			&row.AttendeeTitle,
			&row.TicketType,
			&row.BadgeLabel,
			&row.Section,
			&status,
			&channel,
			&row.DiscountMinor,
			&row.FinalPriceMinor,
			&row.Currency,
			&row.CheckedInAt,
			&row.CreatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan attendee export row: %w", scanErr)
		}
		row.Status = domain.TicketStatus(status)
		row.PaymentChannel = domain.PaymentChannel(channel)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate attendee export rows: %w", err)
	}
	return out, nil
}

type UpdateWebhookEndpointParams struct {
	ID                  uuid.UUID
	SetURL              bool
	URL                 string
	SetDescription      bool
	Description         *string
	SetSubscribedEvents bool
	SubscribedEvents    []string
	SetIsActive         bool
	IsActive            bool
}

func (r *PostgresTicketRepository) CreateWebhookEndpoint(ctx context.Context, ep domain.WebhookEndpoint) (domain.WebhookEndpoint, error) {
	if ep.ID == uuid.Nil {
		ep.ID = uuid.New()
	}
	eventsJSON, err := json.Marshal(ep.SubscribedEvents)
	if err != nil {
		return domain.WebhookEndpoint{}, fmt.Errorf("marshal subscribed_events: %w", err)
	}

	row := r.pool.QueryRow(ctx, `
		INSERT INTO webhook_endpoints (
			id, event_id, url, description, secret, subscribed_events, is_active
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, event_id, url, description, secret, subscribed_events, is_active, created_at, updated_at
	`, ep.ID, ep.EventID, ep.URL, ep.Description, ep.Secret, eventsJSON, ep.IsActive)

	created, err := scanWebhookEndpoint(row)
	if err != nil {
		return domain.WebhookEndpoint{}, fmt.Errorf("insert webhook endpoint: %w", err)
	}
	return created, nil
}

func (r *PostgresTicketRepository) ListWebhookEndpoints(ctx context.Context, eventID uuid.UUID) ([]domain.WebhookEndpoint, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT
			w.id,
			w.event_id,
			w.url,
			w.description,
			w.secret,
			w.subscribed_events,
			w.is_active,
			d.status AS last_delivery_status,
			d.delivered_at AS last_delivered_at,
			w.created_at,
			w.updated_at
		FROM webhook_endpoints w
		LEFT JOIN LATERAL (
			SELECT status, delivered_at
			FROM webhook_deliveries
			WHERE webhook_endpoint_id = w.id
			ORDER BY delivered_at DESC
			LIMIT 1
		) d ON TRUE
		WHERE w.event_id = $1
		ORDER BY w.created_at DESC
	`, eventID)
	if err != nil {
		return nil, fmt.Errorf("list webhook endpoints: %w", err)
	}
	defer rows.Close()

	endpoints := make([]domain.WebhookEndpoint, 0)
	for rows.Next() {
		var ep domain.WebhookEndpoint
		var rawEvents []byte
		var lastStatus *string
		if scanErr := rows.Scan(
			&ep.ID,
			&ep.EventID,
			&ep.URL,
			&ep.Description,
			&ep.Secret,
			&rawEvents,
			&ep.IsActive,
			&lastStatus,
			&ep.LastDeliveredAt,
			&ep.CreatedAt,
			&ep.UpdatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan webhook endpoint: %w", scanErr)
		}
		events, decErr := decodePerksJSON(rawEvents)
		if decErr != nil {
			return nil, fmt.Errorf("decode webhook subscribed_events: %w", decErr)
		}
		ep.SubscribedEvents = events
		if lastStatus != nil {
			st := domain.WebhookDeliveryStatus(*lastStatus)
			ep.LastDeliveryStatus = &st
		}
		endpoints = append(endpoints, ep)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate webhook endpoints: %w", err)
	}
	return endpoints, nil
}

func (r *PostgresTicketRepository) GetWebhookEndpointByID(ctx context.Context, webhookID uuid.UUID) (domain.WebhookEndpoint, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, event_id, url, description, secret, subscribed_events, is_active, created_at, updated_at
		FROM webhook_endpoints
		WHERE id = $1
	`, webhookID)

	ep, err := scanWebhookEndpoint(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.WebhookEndpoint{}, domain.ErrNotFound
		}
		return domain.WebhookEndpoint{}, fmt.Errorf("get webhook endpoint by id: %w", err)
	}
	return ep, nil
}

func (r *PostgresTicketRepository) UpdateWebhookEndpoint(ctx context.Context, params UpdateWebhookEndpointParams) (domain.WebhookEndpoint, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.WebhookEndpoint{}, fmt.Errorf("begin update webhook tx: %w", err)
	}
	defer rollbackTx(ctx, tx)

	row := tx.QueryRow(ctx, `
		SELECT id, event_id, url, description, secret, subscribed_events, is_active, created_at, updated_at
		FROM webhook_endpoints
		WHERE id = $1
		FOR UPDATE
	`, params.ID)

	existing, err := scanWebhookEndpoint(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.WebhookEndpoint{}, domain.ErrNotFound
		}
		return domain.WebhookEndpoint{}, fmt.Errorf("lock webhook endpoint for update: %w", err)
	}

	nextURL := existing.URL
	if params.SetURL {
		nextURL = params.URL
	}
	nextDesc := existing.Description
	if params.SetDescription {
		nextDesc = params.Description
	}
	nextEvents := existing.SubscribedEvents
	if params.SetSubscribedEvents {
		nextEvents = params.SubscribedEvents
	}
	nextActive := existing.IsActive
	if params.SetIsActive {
		nextActive = params.IsActive
	}

	eventsJSON, err := json.Marshal(nextEvents)
	if err != nil {
		return domain.WebhookEndpoint{}, fmt.Errorf("marshal updated subscribed_events: %w", err)
	}

	updatedRow := tx.QueryRow(ctx, `
		UPDATE webhook_endpoints
		SET url = $2,
		    description = $3,
		    subscribed_events = $4,
		    is_active = $5,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, event_id, url, description, secret, subscribed_events, is_active, created_at, updated_at
	`, params.ID, nextURL, nextDesc, eventsJSON, nextActive)

	updated, err := scanWebhookEndpoint(updatedRow)
	if err != nil {
		return domain.WebhookEndpoint{}, fmt.Errorf("update webhook endpoint: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.WebhookEndpoint{}, fmt.Errorf("commit update webhook tx: %w", err)
	}
	return updated, nil
}

func (r *PostgresTicketRepository) DeleteWebhookEndpoint(ctx context.Context, webhookID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM webhook_endpoints WHERE id = $1`, webhookID)
	if err != nil {
		return fmt.Errorf("delete webhook endpoint: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PostgresTicketRepository) ListActiveWebhooksForEventType(ctx context.Context, eventID uuid.UUID, eventType string) ([]domain.WebhookEndpoint, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, event_id, url, description, secret, subscribed_events, is_active, created_at, updated_at
		FROM webhook_endpoints
		WHERE event_id = $1
		  AND is_active = TRUE
		  AND subscribed_events ? $2
		ORDER BY created_at ASC
	`, eventID, eventType)
	if err != nil {
		return nil, fmt.Errorf("list active webhooks for event type: %w", err)
	}
	defer rows.Close()

	out := make([]domain.WebhookEndpoint, 0)
	for rows.Next() {
		ep, scanErr := scanWebhookEndpoint(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan active webhook: %w", scanErr)
		}
		out = append(out, ep)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active webhooks: %w", err)
	}
	return out, nil
}

func (r *PostgresTicketRepository) RecordWebhookDelivery(ctx context.Context, d domain.WebhookDelivery) (domain.WebhookDelivery, error) {
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	if d.DeliveredAt.IsZero() {
		d.DeliveredAt = time.Now().UTC()
	}

	var saved domain.WebhookDelivery
	var status string
	if err := r.pool.QueryRow(ctx, `
		INSERT INTO webhook_deliveries (
			id, webhook_endpoint_id, event_type, status, response_status, attempt_count, error_message, delivered_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, webhook_endpoint_id, event_type, status, response_status, attempt_count, error_message, delivered_at
	`, d.ID, d.WebhookEndpointID, d.EventType, string(d.Status), d.ResponseStatus, d.AttemptCount, d.ErrorMessage, d.DeliveredAt).Scan(
		&saved.ID,
		&saved.WebhookEndpointID,
		&saved.EventType,
		&status,
		&saved.ResponseStatus,
		&saved.AttemptCount,
		&saved.ErrorMessage,
		&saved.DeliveredAt,
	); err != nil {
		return domain.WebhookDelivery{}, fmt.Errorf("insert webhook delivery: %w", err)
	}
	saved.Status = domain.WebhookDeliveryStatus(status)
	return saved, nil
}

func (r *PostgresTicketRepository) ListWebhookDeliveries(ctx context.Context, webhookID uuid.UUID, limit int) ([]domain.WebhookDelivery, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, webhook_endpoint_id, event_type, status, response_status, attempt_count, error_message, delivered_at
		FROM webhook_deliveries
		WHERE webhook_endpoint_id = $1
		ORDER BY delivered_at DESC
		LIMIT $2
	`, webhookID, limit)
	if err != nil {
		return nil, fmt.Errorf("list webhook deliveries: %w", err)
	}
	defer rows.Close()

	out := make([]domain.WebhookDelivery, 0)
	for rows.Next() {
		var d domain.WebhookDelivery
		var status string
		if scanErr := rows.Scan(
			&d.ID,
			&d.WebhookEndpointID,
			&d.EventType,
			&status,
			&d.ResponseStatus,
			&d.AttemptCount,
			&d.ErrorMessage,
			&d.DeliveredAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan webhook delivery: %w", scanErr)
		}
		d.Status = domain.WebhookDeliveryStatus(status)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate webhook deliveries: %w", err)
	}
	return out, nil
}

func scanWebhookEndpoint(row rowScanner) (domain.WebhookEndpoint, error) {
	var ep domain.WebhookEndpoint
	var rawEvents []byte
	if err := row.Scan(
		&ep.ID,
		&ep.EventID,
		&ep.URL,
		&ep.Description,
		&ep.Secret,
		&rawEvents,
		&ep.IsActive,
		&ep.CreatedAt,
		&ep.UpdatedAt,
	); err != nil {
		return domain.WebhookEndpoint{}, err
	}
	events, err := decodePerksJSON(rawEvents)
	if err != nil {
		return domain.WebhookEndpoint{}, fmt.Errorf("decode webhook subscribed_events: %w", err)
	}
	ep.SubscribedEvents = events
	return ep, nil
}
