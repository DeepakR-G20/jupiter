package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

const (
	tickKeyPrefix = "md:tick:"
	tickTTL       = 5 * time.Minute
)

// RedisCache stores and retrieves the latest market data ticks from Redis.
type RedisCache struct {
	client *redis.Client
}

// NewRedisCache creates a new RedisCache connected to the given Redis URL.
// The URL should be in the form "redis://host:port" or "redis://host:port/db".
func NewRedisCache(redisURL string) (*RedisCache, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	client := redis.NewClient(opts)

	// Verify connectivity.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}

	return &RedisCache{client: client}, nil
}

// Close shuts down the Redis connection.
func (c *RedisCache) Close() error {
	return c.client.Close()
}

// SetLatestTick stores the latest tick for the given symbol in Redis.
func (c *RedisCache) SetLatestTick(ctx context.Context, symbol string, tick *adapter.MarketTick) error {
	data, err := json.Marshal(tick)
	if err != nil {
		return fmt.Errorf("marshal tick: %w", err)
	}
	key := tickKeyPrefix + symbol
	return c.client.Set(ctx, key, data, tickTTL).Err()
}

// GetLatestTick retrieves the latest tick for a single symbol.
// Returns nil, nil if the key does not exist.
func (c *RedisCache) GetLatestTick(ctx context.Context, symbol string) (*adapter.MarketTick, error) {
	key := tickKeyPrefix + symbol
	data, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		if err == redis.Nil {
			return nil, nil
		}
		return nil, fmt.Errorf("get tick: %w", err)
	}

	var tick adapter.MarketTick
	if err := json.Unmarshal(data, &tick); err != nil {
		return nil, fmt.Errorf("unmarshal tick: %w", err)
	}
	return &tick, nil
}

// GetLatestTicks retrieves the latest ticks for multiple symbols.
// Missing symbols are returned as nil entries in the result slice.
func (c *RedisCache) GetLatestTicks(ctx context.Context, symbols []string) ([]*adapter.MarketTick, error) {
	if len(symbols) == 0 {
		return nil, nil
	}

	keys := make([]string, len(symbols))
	for i, s := range symbols {
		keys[i] = tickKeyPrefix + s
	}

	vals, err := c.client.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, fmt.Errorf("mget ticks: %w", err)
	}

	ticks := make([]*adapter.MarketTick, len(symbols))
	for i, val := range vals {
		if val == nil {
			continue
		}
		s, ok := val.(string)
		if !ok {
			continue
		}
		var tick adapter.MarketTick
		if err := json.Unmarshal([]byte(s), &tick); err != nil {
			continue
		}
		ticks[i] = &tick
	}
	return ticks, nil
}
