package auth

import (
	"chat/globals"
	"context"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

// Per-key rate limit: a sub-key with RateLimit > 0 may make at most that many
// paid model requests per calendar minute. Counts live in Redis under
// token-rpm:<key id>:<minute>, so the limit holds across restarts and is
// shared by every request handler.

// rateCounter adds one to the counter named key (creating it with the given
// lifetime) and returns the new count.
type rateCounter func(key string, ttl time.Duration) (int64, error)

func redisRateCounter(cache *redis.Client) rateCounter {
	return func(key string, ttl time.Duration) (int64, error) {
		ctx := context.Background()
		pipe := cache.TxPipeline()
		incr := pipe.Incr(ctx, key)
		pipe.Expire(ctx, key, ttl)
		if _, err := pipe.Exec(ctx); err != nil {
			return 0, err
		}
		return incr.Val(), nil
	}
}

// CheckTokenRate reports whether one more request with this sub-key is
// within its per-minute limit. When it is not, retryAfter is the number of
// seconds until the next minute starts. If Redis fails, the request is
// allowed (the limit protects capacity; it is not a billing control).
func CheckTokenRate(cache *redis.Client, token *TokenContext, now time.Time) (allowed bool, retryAfter int) {
	if cache == nil {
		return true, 0
	}
	return checkTokenRate(redisRateCounter(cache), token, now)
}

func checkTokenRate(counter rateCounter, token *TokenContext, now time.Time) (bool, int) {
	if token == nil || token.RateLimit <= 0 {
		return true, 0
	}

	key := fmt.Sprintf("token-rpm:%d:%d", token.Id, now.Unix()/60)
	count, err := counter(key, 2*time.Minute)
	if err != nil {
		globals.Warn(fmt.Sprintf("[api-key] rate limit check failed for key %d, allowing the request: %s", token.Id, err.Error()))
		return true, 0
	}
	if count > int64(token.RateLimit) {
		return false, int(60 - now.Unix()%60)
	}
	return true, 0
}
