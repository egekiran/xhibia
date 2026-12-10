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

	if _, err := pool.Exec(ctx, "TRUNCATE TABLE tickets, ticket_types, event_capacities"); err != nil {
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
}
