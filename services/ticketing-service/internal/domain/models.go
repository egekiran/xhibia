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

type DiscountType string

const (
	DiscountTypePercentage DiscountType = "percentage"
	DiscountTypeFixed      DiscountType = "fixed"
)

type PromoCode struct {
	ID            uuid.UUID    `json:"id"`
	EventID       uuid.UUID    `json:"event_id"`
	Code          string       `json:"code"`
	DiscountType  DiscountType `json:"discount_type"`
	DiscountValue int          `json:"discount_value"`
	MaxUses       *int         `json:"max_uses"`
	UsedCount     int          `json:"used_count"`
	ExpiresAt     *time.Time   `json:"expires_at"`
	IsActive      bool         `json:"is_active"`
	CreatedAt     time.Time    `json:"created_at"`
}

type PromoValidationResult struct {
	Code               string       `json:"code"`
	DiscountType       DiscountType `json:"discount_type"`
	DiscountValue      int          `json:"discount_value"`
	OriginalPriceMinor int64        `json:"original_price_minor"`
	DiscountMinor      int64        `json:"discount_minor"`
	FinalPriceMinor    int64        `json:"final_price_minor"`
}

// ComputeDiscount calculates minor-unit discount and final price cleanly without underflow.
func ComputeDiscount(priceMinor int64, discountType DiscountType, discountValue int) (int64, int64) {
	if priceMinor <= 0 || discountValue <= 0 {
		return 0, max(int64(0), priceMinor)
	}
	var discountMinor int64
	switch discountType {
	case DiscountTypePercentage:
		discountMinor = (priceMinor * int64(discountValue)) / 100
		if discountMinor > priceMinor {
			discountMinor = priceMinor
		}
	case DiscountTypeFixed:
		discountMinor = min(priceMinor, int64(discountValue))
	default:
		discountMinor = 0
	}
	return discountMinor, priceMinor - discountMinor
}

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
	TicketTypeID       uuid.UUID      `json:"ticket_type_id"`
	TicketTypeName     string         `json:"ticket_type_name,omitempty"`
	TicketTypePrice    int64          `json:"-"`
	Currency           string         `json:"currency,omitempty"`
	Section            *string        `json:"section"`
	Perks              []string       `json:"perks"`
	BadgeLabel         *string        `json:"badge_label"`
	UserID             uuid.UUID      `json:"user_id"`
	IdempotencyKey     string         `json:"idempotency_key"`
	AttendeeName       string         `json:"attendee_name"`
	AttendeeEmail      string         `json:"attendee_email"`
	AttendeeCompany    *string        `json:"attendee_company"`
	AttendeeTitle      *string        `json:"attendee_title"`
	PaymentID          *uuid.UUID     `json:"payment_id"`
	PaymentChannel     PaymentChannel `json:"payment_channel,omitempty"`
	IssuedByUserID     *uuid.UUID     `json:"issued_by_user_id,omitempty"`
	PromoCodeID        *uuid.UUID     `json:"promo_code_id,omitempty"`
	DiscountMinor      int64          `json:"discount_minor"`
	FinalPriceMinor    *int64         `json:"final_price_minor,omitempty"`
	Status             TicketStatus   `json:"status"`
	QRToken            *string        `json:"qr_token"`
	CheckedInAt        *time.Time     `json:"checked_in_at"`
	CancelledAt        *time.Time     `json:"cancelled_at,omitempty"`
	CancelledByUserID  *uuid.UUID     `json:"cancelled_by_user_id,omitempty"`
	CancellationReason *string        `json:"cancellation_reason,omitempty"`
	RefundID           *string        `json:"refund_id,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

type CancelTicketResult struct {
	Ticket
	RefundedAmountMinor int64  `json:"refunded_amount_minor"`
	RefundStatus        string `json:"refund_status,omitempty"`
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

type TicketCancelledEvent struct {
	EventType           string    `json:"event_type"`
	TicketID            uuid.UUID `json:"ticket_id"`
	EventID             uuid.UUID `json:"event_id"`
	TicketTypeID        uuid.UUID `json:"ticket_type_id"`
	TicketTypeName      string    `json:"ticket_type_name"`
	AttendeeName        string    `json:"attendee_name"`
	AttendeeEmail       string    `json:"attendee_email"`
	RefundedAmountMinor int64     `json:"refunded_amount_minor"`
	Currency            string    `json:"currency"`
	RefundID            *string   `json:"refund_id"`
	Reason              *string   `json:"reason"`
	CancelledAt         time.Time `json:"cancelled_at"`
}

type WaitlistStatus string

const (
	WaitlistStatusWaiting   WaitlistStatus = "waiting"
	WaitlistStatusNotified  WaitlistStatus = "notified"
	WaitlistStatusCancelled WaitlistStatus = "cancelled"
)

type WaitlistEntry struct {
	ID             uuid.UUID      `json:"id"`
	EventID        uuid.UUID      `json:"event_id"`
	TicketTypeID   uuid.UUID      `json:"ticket_type_id"`
	TicketTypeName string         `json:"ticket_type_name,omitempty"`
	UserID         uuid.UUID      `json:"user_id"`
	AttendeeName   string         `json:"attendee_name"`
	AttendeeEmail  string         `json:"attendee_email"`
	Status         WaitlistStatus `json:"status"`
	Position       *int           `json:"position,omitempty"`
	NotifiedAt     *time.Time     `json:"notified_at,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

type WaitlistSpotAvailableEvent struct {
	EventType       string    `json:"event_type"`
	WaitlistEntryID uuid.UUID `json:"waitlist_entry_id"`
	EventID         uuid.UUID `json:"event_id"`
	TicketTypeID    uuid.UUID `json:"ticket_type_id"`
	TicketTypeName  string    `json:"ticket_type_name"`
	AttendeeName    string    `json:"attendee_name"`
	AttendeeEmail   string    `json:"attendee_email"`
}

type TierSummaryItem struct {
	TicketTypeID    uuid.UUID `json:"ticket_type_id"`
	Name            string    `json:"name"`
	BadgeLabel      *string   `json:"badge_label"`
	Section         *string   `json:"section"`
	Quota           int       `json:"quota"`
	SoldCount       int       `json:"sold_count"`
	CheckedInCount  int       `json:"checked_in_count"`
	CancelledCount  int       `json:"cancelled_count"`
	NetRevenueMinor int64     `json:"net_revenue_minor"`
	Currency        string    `json:"currency"`
}

type PaymentChannelSummaryItem struct {
	Channel         PaymentChannel `json:"channel"`
	Count           int            `json:"count"`
	NetRevenueMinor int64          `json:"net_revenue_minor"`
}

type EventSummaryReport struct {
	EventID              uuid.UUID                   `json:"event_id"`
	TotalActiveTickets   int                         `json:"total_active_tickets"`
	TotalCheckedIn       int                         `json:"total_checked_in"`
	TotalCancelled       int                         `json:"total_cancelled"`
	CheckInRate          float64                     `json:"check_in_rate"`
	WaitlistWaitingCount int                         `json:"waitlist_waiting_count"`
	GrossRevenueMinor    int64                       `json:"gross_revenue_minor"`
	TotalDiscountMinor   int64                       `json:"total_discount_minor"`
	NetRevenueMinor      int64                       `json:"net_revenue_minor"`
	Currency             string                      `json:"currency"`
	Tiers                []TierSummaryItem           `json:"tiers"`
	PaymentChannels      []PaymentChannelSummaryItem `json:"payment_channels"`
}

type AttendeeExportRow struct {
	TicketID        uuid.UUID
	AttendeeName    string
	AttendeeEmail   string
	AttendeeCompany *string
	AttendeeTitle   *string
	TicketType      string
	BadgeLabel      *string
	Section         *string
	Status          TicketStatus
	PaymentChannel  PaymentChannel
	DiscountMinor   int64
	FinalPriceMinor int64
	Currency        string
	CheckedInAt     *time.Time
	CreatedAt       time.Time
}

type WebhookDeliveryStatus string

const (
	WebhookDeliverySucceeded WebhookDeliveryStatus = "succeeded"
	WebhookDeliveryFailed    WebhookDeliveryStatus = "failed"
)

type WebhookEndpoint struct {
	ID                 uuid.UUID              `json:"id"`
	EventID            uuid.UUID              `json:"event_id"`
	URL                string                 `json:"url"`
	Description        *string                `json:"description"`
	Secret             string                 `json:"-"`
	SecretMasked       string                 `json:"secret_masked"`
	SubscribedEvents   []string               `json:"subscribed_events"`
	IsActive           bool                   `json:"is_active"`
	LastDeliveryStatus *WebhookDeliveryStatus `json:"last_delivery_status,omitempty"`
	LastDeliveredAt    *time.Time             `json:"last_delivered_at,omitempty"`
	CreatedAt          time.Time              `json:"created_at"`
	UpdatedAt          time.Time              `json:"updated_at"`
}

// WebhookEndpointCreated is returned once upon creation with the full signing secret.
type WebhookEndpointCreated struct {
	WebhookEndpoint
	Secret string `json:"secret"`
}

type WebhookDelivery struct {
	ID                uuid.UUID             `json:"id"`
	WebhookEndpointID uuid.UUID             `json:"webhook_endpoint_id"`
	EventType         string                `json:"event_type"`
	Status            WebhookDeliveryStatus `json:"status"`
	ResponseStatus    *int                  `json:"response_status"`
	AttemptCount      int                   `json:"attempt_count"`
	ErrorMessage      *string               `json:"error_message"`
	DeliveredAt       time.Time             `json:"delivered_at"`
}

type CheckinSnapshotPass struct {
	TicketID        uuid.UUID    `json:"ticket_id"`
	QRToken         string       `json:"qr_token"`
	AttendeeName    string       `json:"attendee_name"`
	AttendeeEmail   string       `json:"attendee_email"`
	AttendeeCompany *string      `json:"attendee_company"`
	AttendeeTitle   *string      `json:"attendee_title"`
	TicketTypeName  string       `json:"ticket_type_name"`
	BadgeLabel      *string      `json:"badge_label"`
	Section         *string      `json:"section"`
	Perks           []string     `json:"perks"`
	Status          TicketStatus `json:"status"`
	CheckedInAt     *time.Time   `json:"checked_in_at"`
}

type CheckinSnapshot struct {
	EventID  uuid.UUID             `json:"event_id"`
	SyncedAt time.Time             `json:"synced_at"`
	Total    int                   `json:"total"`
	Passes   []CheckinSnapshotPass `json:"passes"`
}

const (
	CheckinSyncStatusSynced           = "synced"
	CheckinSyncStatusAlreadyCheckedIn = "already_checked_in"
	CheckinSyncStatusRejected         = "rejected"
)

type CheckinSyncRecordResult struct {
	QRToken string `json:"qr_token"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
}

type CheckinSyncResponse struct {
	Synced           int                       `json:"synced"`
	AlreadyCheckedIn int                       `json:"already_checked_in"`
	Rejected         int                       `json:"rejected"`
	Results          []CheckinSyncRecordResult `json:"results"`
}
