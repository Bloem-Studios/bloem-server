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
	resolvesPerMinute = 60
	rateWindow        = time.Minute
)

// budget is one per-account allowance: its name keeps its count apart.
type budget struct {
	name  string
	limit int
}

var (
	searchBudget  = budget{"search", searchesPerMinute}
	resolveBudget = budget{"resolve", resolvesPerMinute}
)

// limiter counts calls per account and budget in fixed one-minute windows.
type limiter interface {
	// Allow counts one call for user against b. When the account is over the
	// budget's limit it returns false and how long until the window ends.
	Allow(ctx context.Context, b budget, user int, now time.Time) (bool, time.Duration)
}

func windowOf(now time.Time) (id int64, retry time.Duration) {
	id = now.UnixNano() / int64(rateWindow)
	end := time.Unix(0, (id+1)*int64(rateWindow))
	return id, end.Sub(now)
}

// memLimiter is the in-process limiter.
type memLimiter struct {
	mu sync.Mutex
	m  map[memKey]memWindow
}

type memKey struct {
	budget string
	user   int
}

type memWindow struct {
	id    int64
	count int
}

func newMemLimiter() *memLimiter { return &memLimiter{m: map[memKey]memWindow{}} }

func (l *memLimiter) Allow(_ context.Context, b budget, user int, now time.Time) (bool, time.Duration) {
	id, retry := windowOf(now)
	k := memKey{b.name, user}
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.m[k]
	if w.id != id {
		for u, o := range l.m { // drop other accounts' stale windows
			if o.id != id {
				delete(l.m, u)
			}
		}
		w = memWindow{id: id}
	}
	w.count++
	l.m[k] = w
	return w.count <= b.limit, retry
}

// redisLimiter shares the count between nodes. If Redis fails, calls pass.
type redisLimiter struct{ rdb *redis.Client }

func (l redisLimiter) Allow(ctx context.Context, b budget, user int, now time.Time) (bool, time.Duration) {
	id, retry := windowOf(now)
	key := fmt.Sprintf("%srate:%s:%d:%d", keyPrefix, b.name, user, id)
	n, err := l.rdb.Incr(ctx, key).Result()
	if err != nil {
		return true, 0
	}
	if n == 1 {
		_ = l.rdb.Expire(ctx, key, 2*rateWindow).Err()
	}
	return n <= int64(b.limit), retry
}
