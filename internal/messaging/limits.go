package messaging

import (
	"time"
)

// Limits are byte rates and a common burst size for the pub/sub budgets.
type Limits struct {
	Ingress, Fanout, Subscriber int
	Burst                       int
}

type bucket struct {
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newBucket(rate, burst int) bucket {
	return bucket{rate: float64(rate), burst: float64(burst), tokens: float64(burst), last: time.Now()}
}

// delay refills the bucket and returns how long until size bytes are available.
func (b *bucket) delay(now time.Time, size int) time.Duration {
	b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	b.last = now
	if missing := float64(size) - b.tokens; missing > 0 {
		return max(time.Nanosecond, time.Duration(missing/b.rate*float64(time.Second)))
	}
	return 0
}
