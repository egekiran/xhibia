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

	if _, err := pool.Exec(ctx, "TRUNCATE TABLE tickets, ticket_types"); err != nil {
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
}
