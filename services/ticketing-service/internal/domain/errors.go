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
	ErrPaymentUpstream   = errors.New("payment service unavailable")
	ErrIdempotencyConflict = errors.New("idempotency key belongs to another user")
)
