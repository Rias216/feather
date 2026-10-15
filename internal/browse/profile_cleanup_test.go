package browse

import (
	"errors"
	"testing"
	"time"
)

func TestBrowserProfileCleanupImmediateSuccess(t *testing.T) {
	calls := 0
	err := cleanupBrowserProfile(func() error { calls++; return nil }, time.Second)
	if err != nil || calls != 1 {
		t.Fatalf("cleanup calls=%d error=%v", calls, err)
	}
}

func TestBrowserProfileCleanupRetriesTransientLocks(t *testing.T) {
	calls := 0
	err := cleanupBrowserProfile(func() error {
		calls++
		if calls < 3 {
			return errors.New("profile mapping still held")
		}
		return nil
	}, time.Second)
	if err != nil || calls != 3 {
		t.Fatalf("cleanup calls=%d error=%v", calls, err)
	}
}

func TestBrowserProfileCleanupBoundsPersistentFailure(t *testing.T) {
	locked := errors.New("profile remains locked")
	calls := 0
	started := time.Now()
	err := cleanupBrowserProfile(func() error { calls++; return locked }, 30*time.Millisecond)
	if !errors.Is(err, locked) || calls < 2 {
		t.Fatalf("cleanup calls=%d error=%v", calls, err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("bounded cleanup took %s", elapsed)
	}
}
