package lock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestTryAcquirePreventsConcurrentHolders(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "nested", "ingest.lock")

	first, err := TryAcquire(lockPath)
	if err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}

	second, err := TryAcquire(lockPath)
	if !errors.Is(err, ErrLocked) {
		if second != nil {
			_ = second.Release()
		}
		t.Fatalf("expected ErrLocked, got %v", err)
	}

	if err := first.Release(); err != nil {
		t.Fatalf("release failed: %v", err)
	}

	third, err := TryAcquire(lockPath)
	if err != nil {
		t.Fatalf("re-acquire after release failed: %v", err)
	}
	if err := third.Release(); err != nil {
		t.Fatalf("second release failed: %v", err)
	}
}
