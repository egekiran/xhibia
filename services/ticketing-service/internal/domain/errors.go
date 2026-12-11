package domain

import "errors"

var (
	ErrNotFound          = errors.New("resource not found")
	ErrForbidden         = errors.New("forbidden")
	ErrInvalidInput      = errors.New("invalid input")
	ErrSoldOut           = errors.New("ticket type quota exhausted")
	ErrTicketInactive    = errors.New("ticket type is not active")
	ErrAlreadyCheckedIn  = errors.New("already_checked_in")
	ErrInvalidState      = errors.New("invalid ticket state")
	ErrPaymentPending    = errors.New("payment_still_pending")
	ErrPaymentUpstream      = errors.New("payment service unavailable")
	ErrIdempotencyConflict  = errors.New("idempotency key belongs to another user")
	ErrSalesNotStarted      = errors.New("sales_not_started")
	ErrSalesEnded           = errors.New("sales_ended")
	ErrPerUserLimitReached  = errors.New("per_user_limit_reached")
	ErrEventCapacityReached = errors.New("event_capacity_reached")
	ErrDuplicatePromoCode   = errors.New("duplicate_promo_code")
	ErrPromoNotFound        = errors.New("promo_not_found")
	ErrPromoInactive        = errors.New("promo_inactive")
	ErrPromoExpired                = errors.New("promo_expired")
	ErrPromoQuotaExceeded          = errors.New("promo_quota_exceeded")
	ErrTicketAlreadyCancelled      = errors.New("ticket_already_cancelled")
	ErrCannotCancelCheckedInTicket = errors.New("cannot_cancel_checked_in_ticket")
	ErrTierNotSoldOut              = errors.New("tier_not_sold_out")
	ErrAlreadyOnWaitlist           = errors.New("already_on_waitlist")
)
