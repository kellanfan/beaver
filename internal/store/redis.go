package store

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisQuota tracks per-department daily token usage.
type RedisQuota struct {
	client *redis.Client
}

// NewRedisQuota builds a Redis-backed quota reader/incrementer.
func NewRedisQuota(addr string) *RedisQuota {
	return &RedisQuota{client: redis.NewClient(&redis.Options{Addr: addr})}
}

// QuotaKey follows the spec: quota:{dept}:{YYYYMMDD}.
func QuotaKey(dept string, day time.Time) string {
	return fmt.Sprintf("quota:%s:%s", dept, day.Format("20060102"))
}

// GetUsed returns today's used tokens for a department. A missing key means 0.
func (q *RedisQuota) GetUsed(ctx context.Context, key string) (int64, error) {
	v, err := q.client.Get(ctx, key).Int64()
	if err == redis.Nil {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("redis get: %w", err)
	}
	return v, nil
}

// IncrBy adds tokens to today's counter and refreshes its 48h TTL.
func (q *RedisQuota) IncrBy(ctx context.Context, key string, amount int64) error {
	pipe := q.client.TxPipeline()
	pipe.IncrBy(ctx, key, amount)
	pipe.Expire(ctx, key, 48*time.Hour)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("redis incr: %w", err)
	}
	return nil
}

// SetUsed sets the counter (used by tests / connectors reporting usage).
func (q *RedisQuota) SetUsed(ctx context.Context, key string, value int64) error {
	if err := q.client.Set(ctx, key, strconv.FormatInt(value, 10), 48*time.Hour).Err(); err != nil {
		return fmt.Errorf("redis set: %w", err)
	}
	return nil
}

// Ping checks connectivity.
func (q *RedisQuota) Ping(ctx context.Context) error {
	return q.client.Ping(ctx).Err()
}

// Close releases the client.
func (q *RedisQuota) Close() error { return q.client.Close() }
