package auth

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestPasswordChecksAreTurnedAwayWhenNoTurnComes(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	was := passwords
	t.Cleanup(func() { passwords = was })
	passwords = newLimiter(1, 10*time.Millisecond)
	passwords.slots <- struct{}{} // somebody else is being checked

	if ok, err := VerifyPassword("correct horse battery", hash); ok || !errors.Is(err, ErrBusy) {
		t.Fatalf("verify: ok=%v err=%v", ok, err)
	}
	// An account that does not exist must get the same answer, or being busy would tell them apart.
	if err := VerifyDummy("anything"); !errors.Is(err, ErrBusy) {
		t.Fatalf("dummy: %v", err)
	}
	if _, err := HashPassword("another one"); !errors.Is(err, ErrBusy) {
		t.Fatalf("hash: %v", err)
	}

	<-passwords.slots
	if ok, err := VerifyPassword("correct horse battery", hash); !ok || err != nil {
		t.Fatalf("once there is room: ok=%v err=%v", ok, err)
	}
}

func TestPasswordChecksWaitTheirTurn(t *testing.T) {
	was := passwords
	t.Cleanup(func() { passwords = was })
	passwords = newLimiter(2, time.Minute)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range cap(errs) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := HashPassword("a password")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
