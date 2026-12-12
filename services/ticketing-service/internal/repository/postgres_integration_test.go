package repository_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/repository"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func TestPostgresQuotaLockingAndRedisCheckInIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	redisAddr := os.Getenv("TEST_REDIS_ADDR")
	redisPassword := os.Getenv("TEST_REDIS_PASSWORD")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to run PostgreSQL/Redis integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	if err := repository.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	if _, err := pool.Exec(ctx, "TRUNCATE TABLE webhook_deliveries, webhook_endpoints, waitlist_entries, tickets, promo_codes, ticket_types, event_capacities"); err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	repo := repository.NewPostgresTicketRepository(pool)

	eventID := uuid.New()
	section := "VIP Lounge"
	badgeLabel := "VIP"
	tt, err := repo.CreateTicketType(ctx, domain.TicketType{
		EventID:    eventID,
		Name:       "Postgres FOR UPDATE Pass",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      5,
		IsActive:   true,
		Section:    &section,
		Perks:      []string{"Priority Entry", "Lounge Access"},
		BadgeLabel: &badgeLabel,
	})
	if err != nil {
		t.Fatalf("CreateTicketType failed: %v", err)
	}
	if tt.Section == nil || *tt.Section != section || tt.BadgeLabel == nil || *tt.BadgeLabel != badgeLabel || len(tt.Perks) != 2 {
		t.Fatalf("expected persisted segment metadata, got %+v", tt)
	}

	// 15 concurrent goroutines competing for 5 real PostgreSQL rows locked via SELECT ... FOR UPDATE.
	const workers = 15
	var issuedCount atomic.Int32
	var soldOutCount atomic.Int32
	var firstQR atomic.Value
	var wg sync.WaitGroup
	wg.Add(workers)

	for i := range workers {
		go func(idx int) {
			defer wg.Done()
			res, reserveErr := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
				EventID:        eventID,
				TicketTypeID:   tt.ID,
				UserID:         uuid.New(),
				IdempotencyKey: fmt.Sprintf("pg-race-%s-%d", eventID.String(), idx),
				AttendeeName:   fmt.Sprintf("Attendee %d", idx),
				AttendeeEmail:  fmt.Sprintf("a%d@xhibia.test", idx),
				GenerateQR: func(ticketID, _ uuid.UUID) (string, error) {
					return "qr_" + ticketID.String(), nil
				},
			})
			switch {
			case reserveErr == nil:
				issuedCount.Add(1)
				if res.Ticket.QRToken != nil {
					firstQR.Store(*res.Ticket.QRToken)
				}
			case errors.Is(reserveErr, domain.ErrSoldOut):
				soldOutCount.Add(1)
			default:
				t.Errorf("unexpected postgres reserve error: %v", reserveErr)
			}
		}(i)
	}
	wg.Wait()

	if issuedCount.Load() != 5 || soldOutCount.Load() != 10 {
		t.Fatalf("expected 5 issued and 10 sold_out in real PostgreSQL, got issued=%d sold_out=%d", issuedCount.Load(), soldOutCount.Load())
	}

	// Verify real PostgreSQL check-in + Redis SETNX double-scan protection when TEST_REDIS_ADDR is provided.
	if redisAddr != "" {
		rdb := redis.NewClient(&redis.Options{Addr: redisAddr, Password: redisPassword})
		defer func() {
			if closeErr := rdb.Close(); closeErr != nil {
				t.Errorf("close redis: %v", closeErr)
			}
		}()

		store := repository.NewRedisCheckinStore(rdb)
		qr, ok := firstQR.Load().(string)
		if !ok || qr == "" {
			t.Fatalf("expected at least one generated QR token")
		}

		locked, err := store.AcquireScanLock(ctx, qr, 10*time.Second)
		if err != nil || !locked {
			t.Fatalf("expected first Redis SETNX lock to succeed, locked=%v err=%v", locked, err)
		}
		lockedAgain, err := store.AcquireScanLock(ctx, qr, 10*time.Second)
		if err != nil || lockedAgain {
			t.Fatalf("expected concurrent Redis SETNX lock to fail, locked=%v err=%v", lockedAgain, err)
		}
		if err := store.ReleaseScanLock(ctx, qr); err != nil {
			t.Fatalf("release lock: %v", err)
		}

		badge, err := repo.CheckInByQRToken(ctx, qr, eventID)
		if err != nil {
			t.Fatalf("first postgres CheckInByQRToken failed: %v", err)
		}
		if badge.EventID != eventID || badge.BadgeLabel == nil || *badge.BadgeLabel != badgeLabel || badge.Section == nil || *badge.Section != section || len(badge.Perks) != 2 {
			t.Fatalf("unexpected badge metadata: %+v", badge)
		}
		if _, err := repo.CheckInByQRToken(ctx, qr, eventID); !errors.Is(err, domain.ErrAlreadyCheckedIn) {
			t.Fatalf("expected ErrAlreadyCheckedIn on second postgres check-in, got %v", err)
		}
	}

	// Verify real PostgreSQL sales windows, per-user limits, and cross-tier event total capacity.
	capEventID := uuid.New()
	maxCap := 2
	capSummary, err := repo.SetEventCapacity(ctx, capEventID, &maxCap)
	if err != nil {
		t.Fatalf("SetEventCapacity failed: %v", err)
	}
	if capSummary.MaxCapacity == nil || *capSummary.MaxCapacity != 2 || capSummary.Remaining == nil || *capSummary.Remaining != 2 {
		t.Fatalf("unexpected capacity summary: %+v", capSummary)
	}

	limitOne := 1
	tierA, err := repo.CreateTicketType(ctx, domain.TicketType{
		EventID:    capEventID,
		Name:       "Tier A",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      10,
		IsActive:   true,
		MaxPerUser: &limitOne,
	})
	if err != nil {
		t.Fatalf("create tier A: %v", err)
	}
	tierB, err := repo.CreateTicketType(ctx, domain.TicketType{
		EventID:    capEventID,
		Name:       "Tier B",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      10,
		IsActive:   true,
	})
	if err != nil {
		t.Fatalf("create tier B: %v", err)
	}

	sameUser := uuid.New()
	if _, err := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
		EventID:        capEventID,
		TicketTypeID:   tierA.ID,
		UserID:         sameUser,
		IdempotencyKey: "pg-limit-1",
		AttendeeName:   "User 1",
		AttendeeEmail:  "u1@xhibia.test",
		GenerateQR:     func(id, _ uuid.UUID) (string, error) { return "qr_" + id.String(), nil },
	}); err != nil {
		t.Fatalf("first tier A reserve failed: %v", err)
	}
	if _, err := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
		EventID:        capEventID,
		TicketTypeID:   tierA.ID,
		UserID:         sameUser,
		IdempotencyKey: "pg-limit-2",
		AttendeeName:   "User 1 Duplicate",
		AttendeeEmail:  "u1@xhibia.test",
		GenerateQR:     func(id, _ uuid.UUID) (string, error) { return "qr_" + id.String(), nil },
	}); !errors.Is(err, domain.ErrPerUserLimitReached) {
		t.Fatalf("expected ErrPerUserLimitReached, got %v", err)
	}

	// Second seat via tierB succeeds, third seat via tierB hits ErrEventCapacityReached.
	if _, err := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
		EventID:        capEventID,
		TicketTypeID:   tierB.ID,
		UserID:         uuid.New(),
		IdempotencyKey: "pg-cap-2",
		AttendeeName:   "User 2",
		AttendeeEmail:  "u2@xhibia.test",
		GenerateQR:     func(id, _ uuid.UUID) (string, error) { return "qr_" + id.String(), nil },
	}); err != nil {
		t.Fatalf("second seat reserve failed: %v", err)
	}
	if _, err := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
		EventID:        capEventID,
		TicketTypeID:   tierB.ID,
		UserID:         uuid.New(),
		IdempotencyKey: "pg-cap-3",
		AttendeeName:   "User 3",
		AttendeeEmail:  "u3@xhibia.test",
		GenerateQR:     func(id, _ uuid.UUID) (string, error) { return "qr_" + id.String(), nil },
	}); !errors.Is(err, domain.ErrEventCapacityReached) {
		t.Fatalf("expected ErrEventCapacityReached, got %v", err)
	}

	// Verify Desk attendee search, profile edit, and badge print/reprint against real PostgreSQL.
	updatedCompany := "Acme Postgres"
	updatedTitle := "Architect"
	attendees, err := repo.ListDeskAttendees(ctx, repository.ListDeskAttendeesParams{
		EventID: capEventID,
		Query:   "user 1",
		Limit:   50,
	})
	if err != nil || len(attendees) != 1 {
		t.Fatalf("expected 1 desk attendee from postgres, got len=%d err=%v", len(attendees), err)
	}
	edited, err := repo.UpdateDeskAttendee(ctx, repository.UpdateDeskAttendeeParams{
		TicketID:        attendees[0].TicketID,
		SetCompany:      true,
		AttendeeCompany: &updatedCompany,
		SetTitle:        true,
		AttendeeTitle:   &updatedTitle,
	})
	if err != nil || edited.AttendeeCompany == nil || *edited.AttendeeCompany != updatedCompany {
		t.Fatalf("UpdateDeskAttendee failed: %+v (%v)", edited, err)
	}
	badge1, marked1, err := repo.GetOrPrintDeskBadge(ctx, attendees[0].TicketID, true)
	if err != nil || !marked1 || badge1.Reprint || badge1.CheckedInAt == nil {
		t.Fatalf("expected first desk print to mark checked_in (reprint=false), got badge=%+v marked=%v err=%v", badge1, marked1, err)
	}
	badge2, marked2, err := repo.GetOrPrintDeskBadge(ctx, attendees[0].TicketID, true)
	if err != nil || marked2 || !badge2.Reprint {
		t.Fatalf("expected second desk print to return reprint=true, got badge=%+v marked=%v err=%v", badge2, marked2, err)
	}

	// Step 2B: Verify walk-in box office creation (cash payment, checked in, idempotency).
	paidWalkInType, err := repo.CreateTicketType(ctx, domain.TicketType{
		EventID:    eventID,
		Name:       "Door Pass",
		PriceMinor: 25000,
		Currency:   "TRY",
		Quota:      1,
		IsActive:   true,
	})
	if err != nil {
		t.Fatalf("CreateTicketType for walk-in: %v", err)
	}
	opID := uuid.New()
	walkInCompany := "WalkIn Corp"
	walkInTitle := "Founder"
	walkInRes, err := repo.CreateWalkInTicket(ctx, repository.CreateWalkInTicketParams{
		EventID:         eventID,
		TicketTypeID:    paidWalkInType.ID,
		OperatorUserID:  opID,
		AttendeeName:    "Door Visitor",
		AttendeeEmail:   "door@xhibia.test",
		AttendeeCompany: &walkInCompany,
		AttendeeTitle:   &walkInTitle,
		PaymentMethod:   domain.PaymentChannelCash,
		MarkCheckedIn:   true,
		IdempotencyKey:  "pg-walkin-1",
		GenerateQR: func(ticketID, evID uuid.UUID) (string, error) {
			return "qr-walkin-" + ticketID.String(), nil
		},
	})
	if err != nil {
		t.Fatalf("CreateWalkInTicket failed: %v", err)
	}
	if walkInRes.AlreadyExists || walkInRes.Ticket.PaymentChannel != domain.PaymentChannelCash ||
		walkInRes.Ticket.IssuedByUserID == nil || *walkInRes.Ticket.IssuedByUserID != opID ||
		walkInRes.Badge.CheckedInAt == nil || walkInRes.Badge.Reprint {
		t.Fatalf("unexpected walk-in postgres result: %+v", walkInRes)
	}
	// Quota (1) exhausted -> next walk-in fails with ErrSoldOut.
	if _, err := repo.CreateWalkInTicket(ctx, repository.CreateWalkInTicketParams{
		EventID:        eventID,
		TicketTypeID:   paidWalkInType.ID,
		OperatorUserID: opID,
		AttendeeName:   "Second Visitor",
		AttendeeEmail:  "door2@xhibia.test",
		PaymentMethod:  domain.PaymentChannelPOS,
		MarkCheckedIn:  true,
		IdempotencyKey: "pg-walkin-2",
		GenerateQR: func(ticketID, evID uuid.UUID) (string, error) {
			return "qr-walkin-" + ticketID.String(), nil
		},
	}); err != domain.ErrSoldOut {
		t.Fatalf("expected ErrSoldOut on second walk-in, got %v", err)
	}

	// Step 3A: Verify atomic find-or-create system ticket_type & idempotency for exhibitor pass issuance.
	exhibitorID := uuid.New()
	guestCompany := "Partner Inc"
	guestTitle := "VP Sales"
	passRes1, err := repo.IssueExhibitorPass(ctx, repository.IssueExhibitorPassParams{
		EventID:         eventID,
		ExhibitorID:     exhibitorID,
		IdempotencyKey:  "pg-exhibitor-invitee-1",
		TicketTypeName:  "Exhibitor Guest Invitation",
		BadgeLabel:      "Guest",
		AttendeeName:    "Guest Invitee",
		AttendeeEmail:   "guest@partner.test",
		AttendeeCompany: &guestCompany,
		AttendeeTitle:   &guestTitle,
		GenerateQR: func(ticketID, evID uuid.UUID) (string, error) {
			return "qr-guest-" + ticketID.String(), nil
		},
	})
	if err != nil {
		t.Fatalf("IssueExhibitorPass failed: %v", err)
	}
	if passRes1.AlreadyExists || passRes1.Ticket.BadgeLabel == nil || *passRes1.Ticket.BadgeLabel != "Guest" ||
		passRes1.Ticket.PaymentChannel != domain.PaymentChannelFree {
		t.Fatalf("unexpected exhibitor pass result: %+v", passRes1)
	}
	// Replay with same idempotency_key returns existing ticket cleanly.
	passResReplay, err := repo.IssueExhibitorPass(ctx, repository.IssueExhibitorPassParams{
		EventID:        eventID,
		ExhibitorID:    exhibitorID,
		IdempotencyKey: "pg-exhibitor-invitee-1",
		TicketTypeName: "Exhibitor Guest Invitation",
		BadgeLabel:     "Guest",
		AttendeeName:   "Guest Invitee",
		AttendeeEmail:  "guest@partner.test",
		GenerateQR: func(ticketID, evID uuid.UUID) (string, error) {
			return "qr-guest-replay-" + ticketID.String(), nil
		},
	})
	if err != nil || !passResReplay.AlreadyExists || passResReplay.Ticket.ID != passRes1.Ticket.ID {
		t.Fatalf("expected idempotent replay on exhibitor pass, got %+v (%v)", passResReplay, err)
	}

	// Step 4A: Verify real PostgreSQL promo codes, discounts, 100% free issuance, and concurrent quota locking.
	promoEventID := uuid.New()
	promoTier, err := repo.CreateTicketType(ctx, domain.TicketType{
		EventID:    promoEventID,
		Name:       "Paid Conference Pass",
		PriceMinor: 10000,
		Currency:   "TRY",
		Quota:      50,
		IsActive:   true,
	})
	if err != nil {
		t.Fatalf("create promo tier: %v", err)
	}

	maxThree := 3
	freePromo, err := repo.CreatePromoCode(ctx, domain.PromoCode{
		EventID:       promoEventID,
		Code:          "PGFREE100",
		DiscountType:  domain.DiscountTypePercentage,
		DiscountValue: 100,
		MaxUses:       &maxThree,
		IsActive:      true,
	})
	if err != nil {
		t.Fatalf("CreatePromoCode failed: %v", err)
	}
	if _, err := repo.CreatePromoCode(ctx, domain.PromoCode{
		EventID:       promoEventID,
		Code:          "PGFREE100",
		DiscountType:  domain.DiscountTypePercentage,
		DiscountValue: 10,
		IsActive:      true,
	}); !errors.Is(err, domain.ErrDuplicatePromoCode) {
		t.Fatalf("expected ErrDuplicatePromoCode in postgres, got %v", err)
	}

	const promoWorkers = 12
	var promoIssued atomic.Int32
	var promoExhausted atomic.Int32
	var promoWG sync.WaitGroup
	promoWG.Add(promoWorkers)
	for i := range promoWorkers {
		go func(idx int) {
			defer promoWG.Done()
			res, rErr := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
				EventID:        promoEventID,
				TicketTypeID:   promoTier.ID,
				UserID:         uuid.New(),
				IdempotencyKey: fmt.Sprintf("pg-promo-race-%d", idx),
				AttendeeName:   fmt.Sprintf("Promo Racer %d", idx),
				AttendeeEmail:  fmt.Sprintf("pr%d@xhibia.test", idx),
				PromoCode:      "PGFREE100",
				GenerateQR:     func(id, _ uuid.UUID) (string, error) { return "qr_promo_" + id.String(), nil },
			})
			switch {
			case rErr == nil:
				if res.FinalPriceMinor != 0 || res.Ticket.DiscountMinor != 10000 ||
					res.Ticket.PaymentChannel != domain.PaymentChannelFree ||
					res.Ticket.Status != domain.TicketStatusIssued ||
					res.Ticket.PromoCodeID == nil || *res.Ticket.PromoCodeID != freePromo.ID {
					t.Errorf("unexpected 100%% promo ticket: %+v", res.Ticket)
				}
				promoIssued.Add(1)
			case errors.Is(rErr, domain.ErrPromoQuotaExceeded):
				promoExhausted.Add(1)
			default:
				t.Errorf("unexpected postgres promo reserve error: %v", rErr)
			}
		}(i)
	}
	promoWG.Wait()
	if promoIssued.Load() != 3 || promoExhausted.Load() != promoWorkers-3 {
		t.Fatalf("expected 3 issued and %d promo_quota_exceeded in postgres, got issued=%d exhausted=%d",
			promoWorkers-3, promoIssued.Load(), promoExhausted.Load())
	}

	// Verify 20% discount + cancellation releases promo used_count.
	maxOne := 1
	_, err = repo.CreatePromoCode(ctx, domain.PromoCode{
		EventID:       promoEventID,
		Code:          "PG20",
		DiscountType:  domain.DiscountTypePercentage,
		DiscountValue: 20,
		MaxUses:       &maxOne,
		IsActive:      true,
	})
	if err != nil {
		t.Fatalf("create PG20 promo: %v", err)
	}
	res20, err := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
		EventID:        promoEventID,
		TicketTypeID:   promoTier.ID,
		UserID:         uuid.New(),
		IdempotencyKey: "pg-promo-20-1",
		AttendeeName:   "Discounted Buyer",
		AttendeeEmail:  "disc@xhibia.test",
		PromoCode:      "PG20",
		GenerateQR:     func(id, _ uuid.UUID) (string, error) { return "qr_" + id.String(), nil },
	})
	if err != nil {
		t.Fatalf("reserve PG20 failed: %v", err)
	}
	if res20.FinalPriceMinor != 8000 || res20.Ticket.DiscountMinor != 2000 || res20.Ticket.Status != domain.TicketStatusPendingPayment {
		t.Fatalf("unexpected PG20 reservation: %+v", res20)
	}
	// Cancelling the pending ticket releases both ticket_type sold_count and promo_code used_count.
	if _, err := repo.CancelTicketAndReleaseQuota(ctx, res20.Ticket.ID); err != nil {
		t.Fatalf("cancel PG20 ticket failed: %v", err)
	}
	reloadedPG20, err := repo.GetPromoCodeByEventAndCode(ctx, promoEventID, "PG20")
	if err != nil || reloadedPG20.UsedCount != 0 {
		t.Fatalf("expected PG20 used_count restored to 0 after cancel, got %+v (%v)", reloadedPG20, err)
	}

	// Step 4B: CancelIssuedTicket releases both tier sold_count and promo used_count atomically,
	// stores cancellation metadata, and blocks re-cancel or cancelling checked-in tickets.
	resIssued, err := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
		EventID:        promoEventID,
		TicketTypeID:   promoTier.ID,
		UserID:         uuid.New(),
		IdempotencyKey: "pg-cancel-issued-1",
		AttendeeName:   "Cancelable Buyer",
		AttendeeEmail:  "cancelable@xhibia.test",
		PromoCode:      "PG20",
		GenerateQR:     func(id, _ uuid.UUID) (string, error) { return "qr_cancel_" + id.String(), nil },
	})
	if err != nil {
		t.Fatalf("reserve for cancel issued test failed: %v", err)
	}
	issuedForCancel, _, err := repo.MarkTicketIssued(ctx, resIssued.Ticket.ID, func(id, _ uuid.UUID) (string, error) {
		return "qr_cancel_" + id.String(), nil
	})
	if err != nil || issuedForCancel.QRToken == nil {
		t.Fatalf("MarkTicketIssued failed: %v", err)
	}

	cancellerID := uuid.New()
	cancelReason := "Attendee changed plans"
	refundID := "re_pg_test_123"
	cancelledIssued, err := repo.CancelIssuedTicket(ctx, repository.CancelIssuedTicketParams{
		TicketID:          issuedForCancel.ID,
		CancelledByUserID: cancellerID,
		Reason:            &cancelReason,
		RefundID:          &refundID,
	})
	if err != nil {
		t.Fatalf("CancelIssuedTicket failed: %v", err)
	}
	if cancelledIssued.Status != domain.TicketStatusCancelled ||
		cancelledIssued.CancelledAt == nil ||
		cancelledIssued.CancelledByUserID == nil || *cancelledIssued.CancelledByUserID != cancellerID ||
		cancelledIssued.CancellationReason == nil || *cancelledIssued.CancellationReason != cancelReason ||
		cancelledIssued.RefundID == nil || *cancelledIssued.RefundID != refundID {
		t.Fatalf("unexpected CancelIssuedTicket metadata: %+v", cancelledIssued)
	}
	reloadedPG20After, err := repo.GetPromoCodeByEventAndCode(ctx, promoEventID, "PG20")
	if err != nil || reloadedPG20After.UsedCount != 0 {
		t.Fatalf("expected PG20 used_count=0 after CancelIssuedTicket, got %+v (%v)", reloadedPG20After, err)
	}
	if _, err := repo.CancelIssuedTicket(ctx, repository.CancelIssuedTicketParams{
		TicketID:          issuedForCancel.ID,
		CancelledByUserID: cancellerID,
	}); !errors.Is(err, domain.ErrTicketAlreadyCancelled) {
		t.Fatalf("expected ErrTicketAlreadyCancelled on repeat cancel, got %v", err)
	}
	if _, err := repo.CheckInByQRToken(ctx, *issuedForCancel.QRToken, promoEventID); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState checking in cancelled ticket, got %v", err)
	}
	// Checked-in ticket cannot be cancelled.
	if _, err := repo.CancelIssuedTicket(ctx, repository.CancelIssuedTicketParams{
		TicketID:          attendees[0].TicketID,
		CancelledByUserID: cancellerID,
	}); !errors.Is(err, domain.ErrCannotCancelCheckedInTicket) {
		t.Fatalf("expected ErrCannotCancelCheckedInTicket on checked-in ticket, got %v", err)
	}

	// Step 4C: Waitlist FIFO join, duplicate guard, leave, and FOR UPDATE SKIP LOCKED claim.
	wlEventID := uuid.New()
	wlTier, err := repo.CreateTicketType(ctx, domain.TicketType{
		EventID:    wlEventID,
		Name:       "PG Waitlist Tier",
		PriceMinor: 0,
		Currency:   "TRY",
		Quota:      1,
		IsActive:   true,
	})
	if err != nil {
		t.Fatalf("create waitlist tier: %v", err)
	}
	user1 := uuid.New()
	user2 := uuid.New()
	user3 := uuid.New()

	if _, err := repo.JoinWaitlist(ctx, repository.JoinWaitlistParams{
		TicketTypeID:  wlTier.ID,
		UserID:        user2,
		AttendeeName:  "Waiter 2",
		AttendeeEmail: "w2@xhibia.test",
	}); !errors.Is(err, domain.ErrTierNotSoldOut) {
		t.Fatalf("expected ErrTierNotSoldOut before tier sold out, got %v", err)
	}

	if _, err := repo.ReserveAndCreateTicket(ctx, repository.ReserveTicketParams{
		EventID:        wlEventID,
		TicketTypeID:   wlTier.ID,
		UserID:         user1,
		IdempotencyKey: "pg-wl-fill-1",
		AttendeeName:   "Holder 1",
		AttendeeEmail:  "h1@xhibia.test",
		GenerateQR:     func(id, _ uuid.UUID) (string, error) { return "qr_wl_" + id.String(), nil },
	}); err != nil {
		t.Fatalf("fill wl tier: %v", err)
	}

	wEntry1, err := repo.JoinWaitlist(ctx, repository.JoinWaitlistParams{
		TicketTypeID:  wlTier.ID,
		UserID:        user2,
		AttendeeName:  "Waiter 2",
		AttendeeEmail: "w2@xhibia.test",
	})
	if err != nil || wEntry1.Position == nil || *wEntry1.Position != 1 {
		t.Fatalf("expected wEntry1 position=1, got %+v (%v)", wEntry1, err)
	}
	if _, err := repo.JoinWaitlist(ctx, repository.JoinWaitlistParams{
		TicketTypeID:  wlTier.ID,
		UserID:        user2,
		AttendeeName:  "Waiter 2",
		AttendeeEmail: "w2@xhibia.test",
	}); !errors.Is(err, domain.ErrAlreadyOnWaitlist) {
		t.Fatalf("expected ErrAlreadyOnWaitlist, got %v", err)
	}
	wEntry2, err := repo.JoinWaitlist(ctx, repository.JoinWaitlistParams{
		TicketTypeID:  wlTier.ID,
		UserID:        user3,
		AttendeeName:  "Waiter 3",
		AttendeeEmail: "w3@xhibia.test",
	})
	if err != nil || wEntry2.Position == nil || *wEntry2.Position != 2 {
		t.Fatalf("expected wEntry2 position=2, got %+v (%v)", wEntry2, err)
	}

	claimed, err := repo.ClaimNextWaitlistEntry(ctx, wlTier.ID)
	if err != nil || claimed == nil || claimed.ID != wEntry1.ID || claimed.Status != domain.WaitlistStatusNotified {
		t.Fatalf("expected ClaimNextWaitlistEntry to promote wEntry1, got %+v (%v)", claimed, err)
	}

	my3, err := repo.ListMyWaitlist(ctx, user3)
	if err != nil || len(my3) != 1 || my3[0].Position == nil || *my3[0].Position != 1 {
		t.Fatalf("expected user3 shifted to position=1, got %+v (%v)", my3, err)
	}
	if _, err := repo.LeaveWaitlist(ctx, wlTier.ID, user3); err != nil {
		t.Fatalf("leave waitlist user3: %v", err)
	}
	claimedEmpty, err := repo.ClaimNextWaitlistEntry(ctx, wlTier.ID)
	if err != nil || claimedEmpty != nil {
		t.Fatalf("expected nil when waitlist empty, got %+v (%v)", claimedEmpty, err)
	}

	// Step 5A: Event Summary SQL aggregation & Attendee Export query against real PostgreSQL.
	pgSummary, err := repo.GetEventSummary(ctx, promoEventID)
	if err != nil {
		t.Fatalf("GetEventSummary failed: %v", err)
	}
	if pgSummary.TotalActiveTickets != 3 || pgSummary.TotalCancelled != 2 || len(pgSummary.PaymentChannels) != 4 {
		t.Fatalf("unexpected pgSummary for promoEventID: %+v", pgSummary)
	}
	cancelledExport, err := repo.ListEventAttendeesForExport(ctx, repository.ExportEventAttendeesParams{
		EventID: promoEventID,
		Status:  func() *domain.TicketStatus { s := domain.TicketStatusCancelled; return &s }(),
	})
	if err != nil || len(cancelledExport) != 2 {
		t.Fatalf("expected 2 cancelled export rows from postgres, got len=%d err=%v", len(cancelledExport), err)
	}

	// Step 5B: Webhook endpoints, JSONB event matching, delivery logs, and cascade delete.
	whDesc := "Postgres Webhook"
	whCreated, err := repo.CreateWebhookEndpoint(ctx, domain.WebhookEndpoint{
		EventID:          promoEventID,
		URL:              "https://hooks.example.com/pg",
		Description:      &whDesc,
		Secret:           "whsec_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		SubscribedEvents: []string{"ticket.issued", "checkin.recorded"},
		IsActive:         true,
	})
	if err != nil {
		t.Fatalf("CreateWebhookEndpoint failed: %v", err)
	}
	httpOK := 200
	if _, err := repo.RecordWebhookDelivery(ctx, domain.WebhookDelivery{
		WebhookEndpointID: whCreated.ID,
		EventType:         "ticket.issued",
		Status:            domain.WebhookDeliverySucceeded,
		ResponseStatus:    &httpOK,
		AttemptCount:      1,
	}); err != nil {
		t.Fatalf("RecordWebhookDelivery failed: %v", err)
	}
	whList, err := repo.ListWebhookEndpoints(ctx, promoEventID)
	if err != nil || len(whList) != 1 || whList[0].LastDeliveryStatus == nil || *whList[0].LastDeliveryStatus != domain.WebhookDeliverySucceeded {
		t.Fatalf("expected 1 webhook with succeeded last delivery, got %+v (%v)", whList, err)
	}
	activeIssued, err := repo.ListActiveWebhooksForEventType(ctx, promoEventID, "ticket.issued")
	if err != nil || len(activeIssued) != 1 {
		t.Fatalf("expected 1 active webhook for ticket.issued, got len=%d err=%v", len(activeIssued), err)
	}
	activeCancelled, err := repo.ListActiveWebhooksForEventType(ctx, promoEventID, "ticket.cancelled")
	if err != nil || len(activeCancelled) != 0 {
		t.Fatalf("expected 0 active webhooks for ticket.cancelled, got len=%d err=%v", len(activeCancelled), err)
	}
	if err := repo.DeleteWebhookEndpoint(ctx, whCreated.ID); err != nil {
		t.Fatalf("DeleteWebhookEndpoint failed: %v", err)
	}

	// Step 6A: Kiosk offline check-in snapshot & CheckInByQRTokenAt against real PostgreSQL.
	snapPasses, err := repo.ListCheckinSnapshot(ctx, promoEventID)
	if err != nil {
		t.Fatalf("ListCheckinSnapshot failed: %v", err)
	}
	if len(snapPasses) != 3 {
		t.Fatalf("expected 3 active passes in snapshot (excluding cancelled), got %d", len(snapPasses))
	}
	var issuedPass *domain.CheckinSnapshotPass
	for i := range snapPasses {
		if snapPasses[i].Status == domain.TicketStatusIssued {
			issuedPass = &snapPasses[i]
			break
		}
	}
	if issuedPass == nil {
		t.Fatalf("expected at least one issued pass in snapshot, got %+v", snapPasses)
	}
	offlineTime := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Microsecond)
	syncedBadge, err := repo.CheckInByQRTokenAt(ctx, issuedPass.QRToken, promoEventID, &offlineTime)
	if err != nil {
		t.Fatalf("CheckInByQRTokenAt failed: %v", err)
	}
	if !syncedBadge.CheckedInAt.Equal(offlineTime) {
		t.Fatalf("expected offline timestamp %v, got %v", offlineTime, syncedBadge.CheckedInAt)
	}
	if _, err := repo.CheckInByQRTokenAt(ctx, issuedPass.QRToken, promoEventID, &offlineTime); !errors.Is(err, domain.ErrAlreadyCheckedIn) {
		t.Fatalf("expected ErrAlreadyCheckedIn on replay, got %v", err)
	}
}
