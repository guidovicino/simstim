package feeds

import "time"

const (
	// onDemandBurst is how many on-demand fetches may come at once: enough
	// for one import of the longest list a visitor can have.
	onDemandBurst = 100
	// onDemandEvery is how often one more is allowed after that.
	onDemandEvery = time.Minute
)

// bucket is a token bucket. It starts full and gains one token per interval,
// up to its capacity. The zero time counts as long ago. It is not safe for
// concurrent use; the registry's mutex guards it.
type bucket struct {
	capacity float64
	every    time.Duration
	tokens   float64
	last     time.Time
}

func newBucket(capacity int, every time.Duration) bucket {
	return bucket{capacity: float64(capacity), every: every, tokens: float64(capacity)}
}

// take uses up a token and reports whether there was one.
func (b *bucket) take(now time.Time) bool {
	if gained := now.Sub(b.last); gained > 0 {
		b.tokens = min(b.capacity, b.tokens+float64(gained)/float64(b.every))
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
