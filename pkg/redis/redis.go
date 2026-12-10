package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/example/siakad-backend/pkg/logger"
)

// Service provides Redis caching operations for application services.
type Service struct {
	Client *goredis.Client
	log    *logger.Logger
}

// NewService dials Redis and verifies connectivity via Ping.
func NewService(log *logger.Logger, host string, port int, password string, db int) (*Service, error) {
	client := goredis.NewClient(&goredis.Options{
		Addr:     fmt.Sprintf("%s:%d", host, port),
		Password: password,
		DB:       db,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}

	return &Service{Client: client, log: log}, nil
}

func (s *Service) SetJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	if s == nil || s.Client == nil {
		return nil
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.Client.Set(ctx, key, payload, ttl).Err()
}

func (s *Service) GetJSON(ctx context.Context, key string, dest any) (bool, error) {
	if s == nil || s.Client == nil {
		return false, nil
	}
	raw, err := s.Client.Get(ctx, key).Bytes()
	if err == goredis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) Delete(ctx context.Context, keys ...string) error {
	if s == nil || s.Client == nil || len(keys) == 0 {
		return nil
	}
	return s.Client.Del(ctx, keys...).Err()
}

func (s *Service) Close() error {
	if s == nil || s.Client == nil {
		return nil
	}
	return s.Client.Close()
}
