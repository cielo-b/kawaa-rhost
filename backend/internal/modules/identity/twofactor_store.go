package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"kawaa/internal/platform/httpx"
)

// Two-factor's short-lived state lives in Redis, not in Postgres: it is only
// useful for minutes, expires by itself, and a table of it would only ever be
// swept. What must last, the confirmed secret and the backup-code hashes, stays
// on the user row.
//
//	kawaa:2fa:challenge:<token hash>   the password was right; a code is awaited
//	kawaa:2fa:attempts:<token hash>    codes tried against that challenge
//	kawaa:2fa:pending:<user id>        a secret scanned but not yet proved

const (
	challengeTTL = 5 * time.Minute
	pendingTTL   = 10 * time.Minute
)

var errTwoFactorUnavailable = httpx.NewError(503, "two_factor_unavailable",
	"Two-step sign-in is not available right now. Try again later.")

// challengeState is what a challenge remembers, so the second step finishes the
// same login the first one started.
type challengeState struct {
	UserID   uuid.UUID  `json:"user_id"`
	OrgID    *uuid.UUID `json:"organization_id,omitempty"`
	DeviceID string     `json:"device_id,omitempty"`
	// Enroll marks a challenge that asks the person to set two-step sign-in up, not to answer it.
	Enroll bool `json:"enroll,omitempty"`
}

func challengeKey(hash string) string { return "kawaa:2fa:challenge:" + hash }
func attemptsKey(hash string) string  { return "kawaa:2fa:attempts:" + hash }
func pendingKey(id uuid.UUID) string  { return "kawaa:2fa:pending:" + id.String() }

func (s *Service) kv() (*redis.Client, error) {
	if s.redis == nil {
		return nil, errTwoFactorUnavailable
	}
	return s.redis, nil
}

func (s *Service) saveChallenge(ctx context.Context, hash string, st challengeState) error {
	rdb, err := s.kv()
	if err != nil {
		return err
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return rdb.Set(ctx, challengeKey(hash), b, challengeTTL).Err()
}

// countAttempt records one guess and says how many have now been made. The count
// is taken before the code is checked, so concurrent guesses add up.
func (s *Service) countAttempt(ctx context.Context, hash string) (int64, error) {
	rdb, err := s.kv()
	if err != nil {
		return 0, err
	}
	pipe := rdb.TxPipeline()
	n := pipe.Incr(ctx, attemptsKey(hash))
	pipe.Expire(ctx, attemptsKey(hash), challengeTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return n.Val(), nil
}

// loadChallenge returns the challenge, or errChallengeExpired when it has timed
// out, was used, or never existed.
func (s *Service) loadChallenge(ctx context.Context, hash string) (*challengeState, error) {
	rdb, err := s.kv()
	if err != nil {
		return nil, err
	}
	raw, err := rdb.Get(ctx, challengeKey(hash)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, errChallengeExpired
	}
	if err != nil {
		return nil, err
	}
	var st challengeState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("challenge: %w", err)
	}
	return &st, nil
}

func (s *Service) dropChallenge(ctx context.Context, hash string) error {
	rdb, err := s.kv()
	if err != nil {
		return err
	}
	return rdb.Del(ctx, challengeKey(hash), attemptsKey(hash)).Err()
}

// consumeChallenge deletes the challenge and reports whether this call was the one
// that did.
func (s *Service) consumeChallenge(ctx context.Context, hash string) (bool, error) {
	rdb, err := s.kv()
	if err != nil {
		return false, err
	}
	n, err := rdb.Del(ctx, challengeKey(hash)).Result()
	if err != nil {
		return false, err
	}
	_ = rdb.Del(ctx, attemptsKey(hash)).Err()
	return n == 1, nil
}

func (s *Service) savePending(ctx context.Context, userID uuid.UUID, sealed string) error {
	rdb, err := s.kv()
	if err != nil {
		return err
	}
	return rdb.Set(ctx, pendingKey(userID), sealed, pendingTTL).Err()
}

// loadPending returns the sealed secret awaiting its first code, or "" when
// there is none (never started, or it timed out).
func (s *Service) loadPending(ctx context.Context, userID uuid.UUID) (string, error) {
	rdb, err := s.kv()
	if err != nil {
		return "", err
	}
	v, err := rdb.Get(ctx, pendingKey(userID)).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return v, err
}

func (s *Service) dropPending(ctx context.Context, userID uuid.UUID) error {
	rdb, err := s.kv()
	if err != nil {
		return err
	}
	return rdb.Del(ctx, pendingKey(userID)).Err()
}
