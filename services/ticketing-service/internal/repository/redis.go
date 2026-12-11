package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	checkinLockPrefix = "checkin:lock:"
	checkinDonePrefix = "checkin:done:"
)

type RedisCheckinStore struct {
	client *redis.Client
}

func NewRedisCheckinStore(client *redis.Client) *RedisCheckinStore {
	return &RedisCheckinStore{client: client}
}

func (s *RedisCheckinStore) Ping(ctx context.Context) error {
	return s.client.Ping(ctx).Err()
}

func (s *RedisCheckinStore) IsCheckedIn(ctx context.Context, qrToken string) (bool, error) {
	exists, err := s.client.Exists(ctx, checkinDonePrefix+qrToken).Result()
	if err != nil {
		return false, fmt.Errorf("redis exists checkin done: %w", err)
	}
	return exists > 0, nil
}

func (s *RedisCheckinStore) AcquireScanLock(ctx context.Context, qrToken string, ttl time.Duration) (bool, error) {
	acquired, err := s.client.SetNX(ctx, checkinLockPrefix+qrToken, "1", ttl).Result()
	if err != nil {
		return false, fmt.Errorf("redis setnx checkin lock: %w", err)
	}
	return acquired, nil
}

func (s *RedisCheckinStore) ReleaseScanLock(ctx context.Context, qrToken string) error {
	if err := s.client.Del(ctx, checkinLockPrefix+qrToken).Err(); err != nil {
		return fmt.Errorf("redis del checkin lock: %w", err)
	}
	return nil
}

func (s *RedisCheckinStore) MarkCheckedIn(ctx context.Context, qrToken string, ttl time.Duration) error {
	if err := s.client.Set(ctx, checkinDonePrefix+qrToken, "1", ttl).Err(); err != nil {
		return fmt.Errorf("redis set checkin done: %w", err)
	}
	return nil
}

func (s *RedisCheckinStore) ClearCheckIn(ctx context.Context, qrToken string) error {
	if err := s.client.Del(ctx, checkinDonePrefix+qrToken, checkinLockPrefix+qrToken).Err(); err != nil {
		return fmt.Errorf("redis del checkin keys: %w", err)
	}
	return nil
}
