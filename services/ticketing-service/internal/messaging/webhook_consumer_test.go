package messaging_test

import (
	"context"
	"testing"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/messaging"
	"github.com/google/uuid"
)

func TestWebhookConsumerProcessMessage(t *testing.T) {
	eventID := uuid.New()
	var gotEventID uuid.UUID
	var gotType string
	var gotBody []byte

	consumer := messaging.NewWebhookConsumer(
		messaging.WebhookConsumerConfig{Queue: "ticketing.webhooks"},
		func(_ context.Context, evID uuid.UUID, evType string, rawBody []byte) error {
			gotEventID = evID
			gotType = evType
			gotBody = rawBody
			return nil
		},
		nil,
	)

	raw := []byte(`{"event_id":"` + eventID.String() + `","ticket_id":"t-1"}`)
	deadLetter, err := consumer.ProcessMessage(context.Background(), "ticket.issued", raw)
	if err != nil || deadLetter {
		t.Fatalf("expected clean ProcessMessage, got deadLetter=%v err=%v", deadLetter, err)
	}
	if gotEventID != eventID || gotType != "ticket.issued" || string(gotBody) != string(raw) {
		t.Fatalf("unexpected dispatched args: id=%s type=%s body=%s", gotEventID, gotType, string(gotBody))
	}

	// Malformed JSON dead-letters immediately.
	if dl, err := consumer.ProcessMessage(context.Background(), "ticket.issued", []byte(`{bad`)); err == nil || !dl {
		t.Fatalf("expected dead-letter on malformed JSON, got dl=%v err=%v", dl, err)
	}
}
