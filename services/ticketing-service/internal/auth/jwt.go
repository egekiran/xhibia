package auth

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var ErrInvalidToken = errors.New("invalid or expired access token")

type Claims struct {
	UserID  uuid.UUID
	Email   string
	Role    domain.UserRole
	EventID *uuid.UUID
}

type rawJWTClaims struct {
	Email   string  `json:"email"`
	Role    string  `json:"role"`
	EventID *string `json:"event_id"`
	jwt.RegisteredClaims
}

type publicKeyResponse struct {
	PublicKey string `json:"public_key"`
}

type Verifier struct {
	issuer        string
	publicKeyURL  string
	inlinePEM     string
	cacheTTL      time.Duration
	httpClient    *http.Client
	mu            sync.RWMutex
	cachedKey     *rsa.PublicKey
	cacheExpireAt time.Time
}

func NewVerifier(issuer, publicKeyURL, inlinePEM string, cacheTTL, httpTimeout time.Duration) *Verifier {
	if cacheTTL <= 0 {
		cacheTTL = time.Hour
	}
	if httpTimeout <= 0 {
		httpTimeout = 5 * time.Second
	}
	return &Verifier{
		issuer:       issuer,
		publicKeyURL: publicKeyURL,
		inlinePEM:    strings.TrimSpace(inlinePEM),
		cacheTTL:     cacheTTL,
		httpClient:   &http.Client{Timeout: httpTimeout},
	}
}

func (v *Verifier) Verify(ctx context.Context, tokenString string) (*Claims, error) {
	tokenString = strings.TrimSpace(tokenString)
	if tokenString == "" {
		return nil, ErrInvalidToken
	}

	pubKey, err := v.resolvePublicKey(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve rsa public key: %w", err)
	}

	rawClaims := &rawJWTClaims{}
	token, err := jwt.ParseWithClaims(
		tokenString,
		rawClaims,
		func(t *jwt.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningMethodRS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method: %s", t.Method.Alg())
			}
			return pubKey, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer(v.issuer),
		jwt.WithIssuedAt(),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}

	userID, err := uuid.Parse(rawClaims.Subject)
	if err != nil {
		return nil, ErrInvalidToken
	}

	role, ok := domain.ParseUserRole(rawClaims.Role)
	if !ok {
		return nil, ErrInvalidToken
	}

	if strings.TrimSpace(rawClaims.Email) == "" {
		return nil, ErrInvalidToken
	}

	var eventID *uuid.UUID
	if rawClaims.EventID != nil && strings.TrimSpace(*rawClaims.EventID) != "" {
		parsedEventID, parseErr := uuid.Parse(strings.TrimSpace(*rawClaims.EventID))
		if parseErr != nil {
			return nil, ErrInvalidToken
		}
		eventID = &parsedEventID
	}

	return &Claims{
		UserID:  userID,
		Email:   rawClaims.Email,
		Role:    role,
		EventID: eventID,
	}, nil
}

func (v *Verifier) resolvePublicKey(ctx context.Context) (*rsa.PublicKey, error) {
	if v.inlinePEM != "" {
		v.mu.RLock()
		if v.cachedKey != nil {
			key := v.cachedKey
			v.mu.RUnlock()
			return key, nil
		}
		v.mu.RUnlock()

		v.mu.Lock()
		defer v.mu.Unlock()
		if v.cachedKey != nil {
			return v.cachedKey, nil
		}
		key, err := jwt.ParseRSAPublicKeyFromPEM([]byte(v.inlinePEM))
		if err != nil {
			return nil, fmt.Errorf("parse inline rsa public key: %w", err)
		}
		v.cachedKey = key
		return key, nil
	}

	now := time.Now()
	v.mu.RLock()
	if v.cachedKey != nil && now.Before(v.cacheExpireAt) {
		key := v.cachedKey
		v.mu.RUnlock()
		return key, nil
	}
	v.mu.RUnlock()

	v.mu.Lock()
	defer v.mu.Unlock()

	if v.cachedKey != nil && time.Now().Before(v.cacheExpireAt) {
		return v.cachedKey, nil
	}

	key, err := v.fetchPublicKey(ctx)
	if err != nil {
		return nil, err
	}
	v.cachedKey = key
	v.cacheExpireAt = time.Now().Add(v.cacheTTL)
	return key, nil
}

func (v *Verifier) fetchPublicKey(ctx context.Context) (*rsa.PublicKey, error) {
	if strings.TrimSpace(v.publicKeyURL) == "" {
		return nil, fmt.Errorf("AUTH_SERVICE_PUBLIC_KEY_URL is not configured")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.publicKeyURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create public key request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch public key from auth-service: %w", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("failed to close auth-service public key response body", "error", closeErr)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth-service public-key endpoint returned HTTP %d", resp.StatusCode)
	}

	var payload publicKeyResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode public key response: %w", err)
	}
	if strings.TrimSpace(payload.PublicKey) == "" {
		return nil, fmt.Errorf("auth-service response missing public_key PEM")
	}

	key, err := jwt.ParseRSAPublicKeyFromPEM([]byte(payload.PublicKey))
	if err != nil {
		return nil, fmt.Errorf("parse fetched rsa public key: %w", err)
	}
	return key, nil
}
