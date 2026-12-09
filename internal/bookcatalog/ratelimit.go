package bookcatalog

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	searchesPerMinute = 30
	rateWindow        = time.Minute
)

// limiter counts searches per account in fixed one-minute windows.
type limiter interface {
	// Allow counts one search for user. When the account is over its limit it
	// returns false and how long until the window ends.
	Allow(ctx context.Context, user int, now time.Time) (bool, time.Duration)
}

func windowOf(now time.Time) (id int64, retry time.Duration) {
	id = now.UnixNano() / int64(rateWindow)
	end := time.Unix(0, (id+1)*int64(rateWindow))
	return id, end.Sub(now)
}

// memLimiter is the in-process limiter.
type memLimiter struct {
	mu sync.Mutex
	m  map[int]memWindow
}

type memWindow struct {
	id    int64
	count int
}

func newMemLimiter() *memLimiter { return &memLimiter{m: map[int]memWindow{}} }

func (l *memLimiter) Allow(_ context.Context, user int, now time.Time) (bool, time.Duration) {
	id, retry := windowOf(now)
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.m[user]
	if w.id != id {
		for u, o := range l.m { // drop other accounts' stale windows
			if o.id != id {
				delete(l.m, u)
			}
		}
		w = memWindow{id: id}
	}
	w.count++
	l.m[user] = w
	return w.count <= searchesPerMinute, retry
}

// redisLimiter shares the count between nodes. If Redis fails, searches pass.
type redisLimiter struct{ rdb *redis.Client }

func (l redisLimiter) Allow(ctx context.Context, user int, now time.Time) (bool, time.Duration) {
	id, retry := windowOf(now)
	key := fmt.Sprintf("%srate:%d:%d", keyPrefix, user, id)
	n, err := l.rdb.Incr(ctx, key).Result()
	if err != nil {
		return true, 0
	}
	if n == 1 {
		_ = l.rdb.Expire(ctx, key, 2*rateWindow).Err()
	}
	return n <= searchesPerMinute, retry
}
