package delivery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMarkerReplacement(t *testing.T) {
	server := uint64(os.Getpid())
	const pane = 4294967295
	lock, err := LockPane(t.Context(), server, pane)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	marker := filepath.Join(lock.Name(), "keep")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	if other, err := LockPane(ctx, server, pane); !errors.Is(err, context.DeadlineExceeded) {
		if other != nil {
			other.Close()
		}
		t.Fatal("lock split after marker replacement", err)
	}
}
