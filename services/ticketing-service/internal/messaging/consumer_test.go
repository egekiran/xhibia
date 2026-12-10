package messaging_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/messaging"
	"github.com/google/uuid"
)

func TestExhibitorPassConsumerProcessBody(t *testing.T) {
	var received []domain.ExhibitorPassRequestedEvent
	consumer := messaging.NewExhibitorPassConsumer(
		messaging.ConsumerConfig{Queue: "ticketing.exhibitor_passes"},
		func(_ context.Context, payload domain.ExhibitorPassRequestedEvent) error {
			if payload.PassKind != domain.PassKindStaff && payload.PassKind != domain.PassKindInvitee {
				return domain.ErrInvalidInput
			}
			received = append(received, payload)
			return nil
		},
		nil,
	)

	// 1. Valid JSON dispatches cleanly.
	validBody, err := json.Marshal(domain.ExhibitorPassRequestedEvent{
		EventType:      "exhibitor.pass_requested",
		IdempotencyKey: "exhibitor-invitee:abc",
		EventID:        uuid.New(),
		ExhibitorID:    uuid.New(),
		ExhibitorName:  "Acme Corp",
		PassKind:       domain.PassKindInvitee,
		AttendeeName:   "Guest One",
		AttendeeEmail:  "guest@example.com",
	})
	if err != nil {
		t.Fatalf("marshal valid payload: %v", err)
	}
	deadLetter, procErr := consumer.ProcessBody(context.Background(), validBody)
	if procErr != nil || deadLetter || len(received) != 1 {
		t.Fatalf("expected clean processing, got deadLetter=%v err=%v len=%d", deadLetter, procErr, len(received))
	}

	// 2. Malformed JSON routes straight to DLQ.
	deadLetter, procErr = consumer.ProcessBody(context.Background(), []byte(`{bad-json`))
	if procErr == nil || !deadLetter {
		t.Fatalf("expected malformed json to dead-letter, got deadLetter=%v err=%v", deadLetter, procErr)
	}

	// 3. Domain validation failure routes straight to DLQ.
	invalidBody, _ := json.Marshal(domain.ExhibitorPassRequestedEvent{
		IdempotencyKey: "bad",
		PassKind:       "unknown",
	})
	deadLetter, procErr = consumer.ProcessBody(context.Background(), invalidBody)
	if !errors.Is(procErr, domain.ErrInvalidInput) || !deadLetter {
		t.Fatalf("expected ErrInvalidInput to dead-letter, got deadLetter=%v err=%v", deadLetter, procErr)
	}
}
