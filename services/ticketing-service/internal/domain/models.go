package domain

import (
	"time"

	"github.com/google/uuid"
)

type UserRole string

const (
	RoleSuperAdmin UserRole = "super_admin"
	RoleOrganizer  UserRole = "organizer"
	RoleExhibitor  UserRole = "exhibitor"
	RoleVisitor    UserRole = "visitor"
	RoleKiosk      UserRole = "kiosk"
)

func ParseUserRole(raw string) (UserRole, bool) {
	switch UserRole(raw) {
	case RoleSuperAdmin, RoleOrganizer, RoleExhibitor, RoleVisitor, RoleKiosk:
		return UserRole(raw), true
	default:
		return "", false
	}
}

type TicketStatus string

const (
	TicketStatusPendingPayment TicketStatus = "pending_payment"
	TicketStatusIssued         TicketStatus = "issued"
	TicketStatusCancelled      TicketStatus = "cancelled"
	TicketStatusCheckedIn      TicketStatus = "checked_in"
)

type PaymentChannel string

const (
	PaymentChannelOnline PaymentChannel = "online"
	PaymentChannelCash   PaymentChannel = "cash"
	PaymentChannelPOS    PaymentChannel = "pos"
	PaymentChannelFree   PaymentChannel = "free"
)

type TicketType struct {
	ID            uuid.UUID  `json:"id"`
	EventID       uuid.UUID  `json:"event_id"`
	Name          string     `json:"name"`
	PriceMinor    int64      `json:"price_minor"`
	Currency      string     `json:"currency"`
	Quota         int        `json:"quota"`
	SoldCount     int        `json:"sold_count"`
	Remaining     int        `json:"remaining_quota"`
	IsActive      bool       `json:"is_active"`
	Section       *string    `json:"section"`
	Perks         []string   `json:"perks"`
	BadgeLabel    *string    `json:"badge_label"`
	SalesStartsAt *time.Time `json:"sales_starts_at"`
	SalesEndsAt   *time.Time `json:"sales_ends_at"`
	MaxPerUser    *int       `json:"max_per_user"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type EventCapacity struct {
	EventID     uuid.UUID `json:"event_id"`
	MaxCapacity *int      `json:"max_capacity"`
	TotalSold   int       `json:"total_sold"`
	Remaining   *int      `json:"remaining"`
}

type Ticket struct {
	ID              uuid.UUID    `json:"id"`
	EventID         uuid.UUID    `json:"event_id"`
	TicketTypeID    uuid.UUID    `json:"ticket_type_id"`
	TicketTypeName  string       `json:"ticket_type_name,omitempty"`
	Section         *string      `json:"section"`
	Perks           []string     `json:"perks"`
	BadgeLabel      *string      `json:"badge_label"`
	UserID          uuid.UUID    `json:"user_id"`
	IdempotencyKey  string       `json:"idempotency_key"`
	AttendeeName    string       `json:"attendee_name"`
	AttendeeEmail   string       `json:"attendee_email"`
	AttendeeCompany *string      `json:"attendee_company"`
	AttendeeTitle   *string      `json:"attendee_title"`
	PaymentID       *uuid.UUID     `json:"payment_id"`
	PaymentChannel  PaymentChannel `json:"payment_channel,omitempty"`
	IssuedByUserID  *uuid.UUID     `json:"issued_by_user_id,omitempty"`
	Status          TicketStatus   `json:"status"`
	QRToken         *string      `json:"qr_token"`
	CheckedInAt     *time.Time   `json:"checked_in_at"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
}

type CheckinBadge struct {
	TicketID        uuid.UUID `json:"ticket_id"`
	EventID         uuid.UUID `json:"event_id"`
	AttendeeName    string    `json:"attendee_name"`
	AttendeeEmail   string    `json:"attendee_email"`
	AttendeeCompany *string   `json:"attendee_company"`
	AttendeeTitle   *string   `json:"attendee_title"`
	TicketTypeName  string    `json:"ticket_type_name"`
	Section         *string   `json:"section"`
	Perks           []string  `json:"perks"`
	BadgeLabel      *string   `json:"badge_label"`
	CheckedInAt     time.Time `json:"checked_in_at"`
}

type DeskAttendee struct {
	TicketID        uuid.UUID    `json:"ticket_id"`
	EventID         uuid.UUID    `json:"event_id"`
	TicketTypeID    uuid.UUID    `json:"ticket_type_id"`
	AttendeeName    string       `json:"attendee_name"`
	AttendeeEmail   string       `json:"attendee_email"`
	AttendeeCompany *string      `json:"attendee_company"`
	AttendeeTitle   *string      `json:"attendee_title"`
	Status          TicketStatus `json:"status"`
	CheckedInAt     *time.Time   `json:"checked_in_at"`
	QRToken         *string      `json:"qr_token"`
	TicketTypeName  string       `json:"ticket_type_name"`
	BadgeLabel      *string        `json:"badge_label"`
	Section         *string        `json:"section"`
	PaymentChannel  PaymentChannel `json:"payment_channel,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
}

type DeskBadge struct {
	TicketID        uuid.UUID      `json:"ticket_id"`
	EventID         uuid.UUID      `json:"event_id"`
	AttendeeName    string         `json:"attendee_name"`
	AttendeeEmail   string         `json:"attendee_email"`
	AttendeeCompany *string        `json:"attendee_company"`
	AttendeeTitle   *string        `json:"attendee_title"`
	TicketTypeName  string         `json:"ticket_type_name"`
	BadgeLabel      *string        `json:"badge_label"`
	Section         *string        `json:"section"`
	Perks           []string       `json:"perks"`
	QRToken         *string        `json:"qr_token"`
	CheckedInAt     *time.Time     `json:"checked_in_at"`
	PaymentChannel  PaymentChannel `json:"payment_channel,omitempty"`
	Reprint         bool           `json:"reprint"`
}

type PassKind string

const (
	PassKindStandard PassKind = "standard"
	PassKindStaff    PassKind = "staff"
	PassKindInvitee  PassKind = "invitee"
)

type ExhibitorPassRequestedEvent struct {
	EventType       string    `json:"event_type"`
	IdempotencyKey  string    `json:"idempotency_key"`
	EventID         uuid.UUID `json:"event_id"`
	ExhibitorID     uuid.UUID `json:"exhibitor_id"`
	ExhibitorName   string    `json:"exhibitor_name"`
	PassKind        PassKind  `json:"pass_kind"`
	AttendeeName    string    `json:"attendee_name"`
	AttendeeEmail   string    `json:"attendee_email"`
	AttendeeCompany *string   `json:"attendee_company"`
	AttendeeTitle   *string   `json:"attendee_title"`
}

type TicketIssuedEvent struct {
	EventType      string    `json:"event_type"`
	TicketID       uuid.UUID `json:"ticket_id"`
	EventID        uuid.UUID `json:"event_id"`
	TicketTypeID   uuid.UUID `json:"ticket_type_id"`
	TicketTypeName string    `json:"ticket_type_name"`
	Section        *string   `json:"section"`
	Perks          []string  `json:"perks"`
	BadgeLabel     *string   `json:"badge_label"`
	PassKind       string    `json:"pass_kind,omitempty"`
	InvitedBy      *string   `json:"invited_by,omitempty"`
	UserID         uuid.UUID `json:"user_id"`
	AttendeeName   string    `json:"attendee_name"`
	AttendeeEmail  string    `json:"attendee_email"`
	QRToken        string    `json:"qr_token"`
	IssuedAt       time.Time `json:"issued_at"`
}
