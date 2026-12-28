package auth_test

import (
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
)

// Compares the limiter with a plain list of every wrong password, over random
// clients, outcomes and pauses.
func TestLoginLimiterAllowsFiveWrongPasswordsPerMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		random := rand.New(rand.NewPCG(1, 2))
		limiter := auth.NewLoginLimiter()
		wrong := map[string][]time.Time{}
		denied := 0

		for i := range 5000 {
			time.Sleep(time.Duration(random.IntN(8000)) * time.Millisecond)
			client := []string{"a", "b"}[random.IntN(2)]
			var recent []time.Time
			for _, at := range wrong[client] {
				if time.Since(at) < time.Minute {
					recent = append(recent, at)
				}
			}

			release, wait := limiter.Reserve(client)

			if allowed := release != nil; allowed != (len(recent) < 5) {
				t.Fatalf("attempt %d: allowed = %v after %d wrong passwords in the last minute", i, allowed, len(recent))
			}
			if release == nil {
				denied++
				if want := time.Minute - time.Since(recent[0]); wait != want {
					t.Fatalf("attempt %d: wait = %v, want %v", i, wait, want)
				}
				continue
			}
			if random.IntN(4) == 0 {
				release()
				continue
			}
			wrong[client] = append(recent, time.Now())
		}
		if denied == 0 {
			t.Error("no attempt reached the limit")
		}
	})
}

func TestLoginLimiterOpensAfterTheWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := auth.NewLoginLimiter()
		for range 5 {
			limiter.Reserve("a")
			time.Sleep(time.Second)
		}
		_, wait := limiter.Reserve("a")

		time.Sleep(wait - time.Nanosecond)
		if release, _ := limiter.Reserve("a"); release != nil {
			t.Error("allowed before the wait ended")
		}
		time.Sleep(time.Nanosecond)
		if release, _ := limiter.Reserve("a"); release == nil {
			t.Error("still denied after the wait")
		}
	})
}

func TestLoginLimiterCountsSimultaneousAttempts(t *testing.T) {
	limiter := auth.NewLoginLimiter()
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if release, _ := limiter.Reserve("a"); release != nil {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if got := allowed.Load(); got != 5 {
		t.Errorf("%d simultaneous attempts allowed, want 5", got)
	}
}
