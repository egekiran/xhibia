package webhook_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/webhook"
	"github.com/google/uuid"
)

func TestHMACSignVerifyAndMaskSecret(t *testing.T) {
	secret, err := webhook.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret failed: %v", err)
	}
	if len(secret) != len("whsec_")+64 {
		t.Fatalf("unexpected secret length: %d (%s)", len(secret), secret)
	}
	masked := webhook.MaskSecret(secret)
	if masked == secret || masked != "whsec_••••"+secret[len(secret)-4:] {
		t.Fatalf("unexpected masked secret: %s", masked)
	}

	body := []byte(`{"event_type":"ticket.issued","event_id":"123"}`)
	ts := int64(1765540000)
	sig := webhook.SignPayload(secret, ts, body)

	if !webhook.VerifySignature(secret, ts, body, sig) {
		t.Fatalf("expected valid HMAC signature")
	}
	if webhook.VerifySignature(secret, ts+1, body, sig) {
		t.Fatalf("expected signature verification to fail on modified timestamp")
	}
	if webhook.VerifySignature(secret, ts, []byte(`{"tampered":true}`), sig) {
		t.Fatalf("expected signature verification to fail on modified body")
	}
	if webhook.VerifySignature("wrong-secret", ts, body, sig) {
		t.Fatalf("expected signature verification to fail on wrong secret")
	}
}

func TestValidateTargetURLSSRFGuard(t *testing.T) {
	blocked := []string{
		"",
		"ftp://example.com/hook",
		"javascript:alert(1)",
		"http://localhost:8080/hook",
		"https://foo.localhost/hook",
		"http://service.local/hook",
		"http://host.docker.internal/hook",
		"http://127.0.0.1:9000/hook",
		"http://10.0.0.5/hook",
		"http://172.16.0.10/hook",
		"http://192.168.1.20/hook",
		"http://169.254.169.254/latest/meta-data",
		"http://100.64.0.1/hook",
		"http://[::1]:8080/hook",
		"https://user:pass@hooks.example.com/hook",
	}
	for _, u := range blocked {
		if _, err := webhook.ValidateTargetURL(u, false); err == nil {
			t.Errorf("expected SSRF guard to reject %q when allowPrivate=false", u)
		}
	}

	if _, err := webhook.ValidateTargetURL("https://hooks.example.com/xhibia", false); err != nil {
		t.Fatalf("expected public https URL allowed, got %v", err)
	}
	if _, err := webhook.ValidateTargetURL("http://127.0.0.1:9999/hook", true); err != nil {
		t.Fatalf("expected loopback URL allowed when allowPrivate=true, got %v", err)
	}
}

func TestDispatcherHMACHeadersAndRetries(t *testing.T) {
	secret, err := webhook.GenerateSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}

	var calls atomic.Int32
	var receivedSig, receivedEvent, receivedDeliveryID, receivedTS string
	var receivedBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		receivedSig = r.Header.Get("X-Xhibia-Signature")
		receivedEvent = r.Header.Get("X-Xhibia-Event")
		receivedDeliveryID = r.Header.Get("X-Xhibia-Delivery-Id")
		receivedTS = r.Header.Get("X-Xhibia-Timestamp")
		receivedBody = body
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dispatcher := webhook.NewDispatcher(
		true,
		2*time.Second,
		webhook.WithBackoffs([]time.Duration{10 * time.Millisecond, 20 * time.Millisecond}),
	)

	ep := domain.WebhookEndpoint{
		ID:      uuid.New(),
		EventID: uuid.New(),
		URL:     srv.URL,
		Secret:  secret,
	}
	payload := []byte(`{"event_type":"ticket.issued","ticket_id":"abc"}`)
	delivery := dispatcher.Deliver(context.Background(), ep, "ticket.issued", payload)

	if delivery.Status != domain.WebhookDeliverySucceeded {
		t.Fatalf("expected succeeded after retries, got %+v", delivery)
	}
	if delivery.AttemptCount != 3 || delivery.ResponseStatus == nil || *delivery.ResponseStatus != 200 {
		t.Fatalf("expected 3 attempts & HTTP 200, got %+v", delivery)
	}
	if receivedEvent != "ticket.issued" || receivedDeliveryID != delivery.ID.String() {
		t.Fatalf("unexpected headers: event=%q delivery_id=%q", receivedEvent, receivedDeliveryID)
	}
	ts, parseErr := strconv.ParseInt(receivedTS, 10, 64)
	if parseErr != nil {
		t.Fatalf("invalid timestamp header %q: %v", receivedTS, parseErr)
	}
	if !webhook.VerifySignature(secret, ts, receivedBody, receivedSig) {
		t.Fatalf("received HMAC signature failed verification")
	}

	// Non-transient 400 should NOT retry.
	var badCalls atomic.Int32
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		badCalls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer badSrv.Close()

	ep.URL = badSrv.URL
	badDelivery := dispatcher.Deliver(context.Background(), ep, "webhook.test", payload)
	if badDelivery.Status != domain.WebhookDeliveryFailed || badDelivery.AttemptCount != 1 || badCalls.Load() != 1 {
		t.Fatalf("expected immediate failure without retries on 400, got %+v calls=%d", badDelivery, badCalls.Load())
	}
}
