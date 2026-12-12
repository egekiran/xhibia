package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/google/uuid"
)

const (
	MaxURLLength          = 500
	MaxErrorMessageLength = 500
	DefaultTimeout        = 5 * time.Second
	DefaultMaxAttempts    = 3
	SecretPrefix          = "whsec_"
)

var (
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
	// defaultBackoffs defines retry delays after attempt 1 and attempt 2.
	defaultBackoffs = []time.Duration{200 * time.Millisecond, 600 * time.Millisecond}
)

// GenerateSecret creates a CSPRNG 32-byte hex signing secret prefixed with whsec_.
func GenerateSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate webhook secret: %w", err)
	}
	return SecretPrefix + hex.EncodeToString(raw), nil
}

// MaskSecret obscures all but the last 4 characters of a webhook secret.
func MaskSecret(secret string) string {
	trimmed := strings.TrimSpace(secret)
	if len(trimmed) <= 4 {
		return SecretPrefix + "••••"
	}
	return SecretPrefix + "••••" + trimmed[len(trimmed)-4:]
}

// SignPayload produces the X-Xhibia-Signature header value: sha256=<hex>.
func SignPayload(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature checks an X-Xhibia-Signature header in constant time.
func VerifySignature(secret string, timestamp int64, body []byte, signature string) bool {
	expected := SignPayload(secret, timestamp, body)
	return hmac.Equal([]byte(expected), []byte(strings.TrimSpace(signature)))
}

// ValidateTargetURL validates scheme, length, and SSRF safety of a webhook URL.
func ValidateTargetURL(rawURL string, allowPrivate bool) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > MaxURLLength {
		return "", domain.ErrInvalidWebhookURL
	}

	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return "", domain.ErrInvalidWebhookURL
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", domain.ErrInvalidWebhookURL
	}
	if u.User != nil {
		return "", domain.ErrInvalidWebhookURL
	}

	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return "", domain.ErrInvalidWebhookURL
	}

	if !allowPrivate {
		if isBlockedHostname(host) {
			return "", domain.ErrInvalidWebhookURL
		}
		if addr, parseErr := netip.ParseAddr(host); parseErr == nil {
			if isPrivateOrDisallowedIP(addr) {
				return "", domain.ErrInvalidWebhookURL
			}
		}
	}

	return trimmed, nil
}

func isBlockedHostname(host string) bool {
	clean := strings.TrimSuffix(strings.ToLower(host), ".")
	if clean == "localhost" || strings.HasSuffix(clean, ".localhost") ||
		strings.HasSuffix(clean, ".local") || strings.HasSuffix(clean, ".internal") {
		return true
	}
	return false
}

func isPrivateOrDisallowedIP(addr netip.Addr) bool {
	unmapped := addr.Unmap()
	return unmapped.IsLoopback() ||
		unmapped.IsPrivate() ||
		unmapped.IsLinkLocalUnicast() ||
		unmapped.IsLinkLocalMulticast() ||
		unmapped.IsMulticast() ||
		unmapped.IsUnspecified() ||
		cgnatPrefix.Contains(unmapped)
}

type Dispatcher struct {
	allowPrivateURLs bool
	httpClient       *http.Client
	backoffs         []time.Duration
}

type DispatcherOption func(*Dispatcher)

func WithBackoffs(delays []time.Duration) DispatcherOption {
	return func(d *Dispatcher) {
		d.backoffs = delays
	}
}

func WithHTTPClient(client *http.Client) DispatcherOption {
	return func(d *Dispatcher) {
		if client != nil {
			d.httpClient = client
		}
	}
}

func NewDispatcher(allowPrivateURLs bool, timeout time.Duration, opts ...DispatcherOption) *Dispatcher {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          50,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   timeout,
		ExpectContinueTimeout: 1 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if allowPrivateURLs {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("parse dial host %q: %w", addr, err)
			}
			if isBlockedHostname(host) {
				return nil, domain.ErrInvalidWebhookURL
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, errors.New("no IP addresses resolved for webhook host")
			}
			for _, ip := range ips {
				if isPrivateOrDisallowedIP(ip) {
					return nil, fmt.Errorf("%w: resolved to disallowed private/loopback IP", domain.ErrInvalidWebhookURL)
				}
			}
			// Dial the validated IP directly to avoid DNS rebinding TOCTOU.
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
	}

	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("stopped after 3 redirects")
			}
			if _, err := ValidateTargetURL(req.URL.String(), allowPrivateURLs); err != nil {
				return err
			}
			return nil
		},
	}

	d := &Dispatcher{
		allowPrivateURLs: allowPrivateURLs,
		httpClient:       client,
		backoffs:         defaultBackoffs,
	}
	for _, opt := range opts {
		opt(d)
	}
	return d
}

// AllowPrivateURLs reports whether loopback/private webhook URLs are permitted.
func (d *Dispatcher) AllowPrivateURLs() bool {
	return d.allowPrivateURLs
}

// Deliver signs rawBody with HMAC-SHA256 and POSTs it to endpoint with bounded retries.
func (d *Dispatcher) Deliver(
	ctx context.Context,
	endpoint domain.WebhookEndpoint,
	eventType string,
	rawBody []byte,
) domain.WebhookDelivery {
	deliveryID := uuid.New()
	result := domain.WebhookDelivery{
		ID:                deliveryID,
		WebhookEndpointID: endpoint.ID,
		EventType:         eventType,
		Status:            domain.WebhookDeliveryFailed,
		AttemptCount:      0,
		DeliveredAt:       time.Now().UTC(),
	}

	if _, err := ValidateTargetURL(endpoint.URL, d.allowPrivateURLs); err != nil {
		msg := truncateString(err.Error(), MaxErrorMessageLength)
		result.AttemptCount = 1
		result.ErrorMessage = &msg
		result.DeliveredAt = time.Now().UTC()
		return result
	}

	maxAttempts := len(d.backoffs) + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		result.AttemptCount = attempt
		timestamp := time.Now().UTC().Unix()
		signature := SignPayload(endpoint.Secret, timestamp, rawBody)

		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(rawBody))
		if reqErr != nil {
			msg := truncateString(reqErr.Error(), MaxErrorMessageLength)
			result.ErrorMessage = &msg
			result.DeliveredAt = time.Now().UTC()
			return result
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Xhibia-Webhooks/1.0")
		req.Header.Set("X-Xhibia-Event", eventType)
		req.Header.Set("X-Xhibia-Delivery-Id", deliveryID.String())
		req.Header.Set("X-Xhibia-Timestamp", strconv.FormatInt(timestamp, 10))
		req.Header.Set("X-Xhibia-Signature", signature)

		resp, doErr := d.httpClient.Do(req)
		if doErr != nil {
			msg := truncateString(doErr.Error(), MaxErrorMessageLength)
			result.ResponseStatus = nil
			result.ErrorMessage = &msg
			result.DeliveredAt = time.Now().UTC()
			if errors.Is(doErr, domain.ErrInvalidWebhookURL) || ctx.Err() != nil {
				return result
			}
			if attempt < maxAttempts {
				if !sleepWithContext(ctx, d.backoffs[attempt-1]) {
					return result
				}
			}
			continue
		}

		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		statusCode := resp.StatusCode
		result.ResponseStatus = &statusCode
		result.DeliveredAt = time.Now().UTC()

		if statusCode >= 200 && statusCode < 300 {
			result.Status = domain.WebhookDeliverySucceeded
			result.ErrorMessage = nil
			return result
		}

		msg := truncateString(fmt.Sprintf("HTTP %d %s", statusCode, http.StatusText(statusCode)), MaxErrorMessageLength)
		result.ErrorMessage = &msg

		// Retry only on 429 or 5xx transient errors.
		if (statusCode == http.StatusTooManyRequests || statusCode >= 500) && attempt < maxAttempts {
			if !sleepWithContext(ctx, d.backoffs[attempt-1]) {
				return result
			}
			continue
		}
		return result
	}

	return result
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func truncateString(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes])
}
