package auth

import (
	"net/http"
	"runtime"
	"time"

	"golang.org/x/crypto/argon2"

	"kawaa/internal/platform/httpx"
)

// Every password hash takes argonMemory and a whole core for its duration, and
// anybody can ask for one by trying to sign in. Unlimited, a burst of sign-ins
// takes memory until the process is killed. So only a few run at once; the rest
// wait their turn, and are turned away if it does not come.

// ErrBusy is returned when a password could not be checked in time. It says
// nothing about whether the password was right.
var ErrBusy = httpx.NewError(http.StatusServiceUnavailable, "server_busy",
	"The server is busy. Please try again in a moment.")

// passwordWait is how long a request waits for its turn.
const passwordWait = 5 * time.Second

type limiter struct {
	slots chan struct{}
	wait  time.Duration
}

func newLimiter(n int, wait time.Duration) *limiter {
	if n <= 0 {
		n = max(2, runtime.GOMAXPROCS(0))
	}
	return &limiter{slots: make(chan struct{}, n), wait: wait}
}

func (l *limiter) key(password, salt []byte, time_, memory uint32, threads uint8, keyLen uint32) ([]byte, error) {
	select {
	case l.slots <- struct{}{}:
	default:
		timer := time.NewTimer(l.wait)
		defer timer.Stop()
		select {
		case l.slots <- struct{}{}:
		case <-timer.C:
			return nil, ErrBusy
		}
	}
	defer func() { <-l.slots }()
	return argon2.IDKey(password, salt, time_, memory, threads, keyLen), nil
}

// passwords limits this process. It is replaced only while starting up.
var passwords = newLimiter(0, passwordWait)

// LimitPasswordChecks sets how many passwords may be hashed or checked at once;
// 0 means one for each CPU, and at least two. Call it before serving requests.
func LimitPasswordChecks(n int) { passwords = newLimiter(n, passwordWait) }
