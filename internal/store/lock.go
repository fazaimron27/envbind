package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Timeout is the default timeout for store operations.
const Timeout = 10 * time.Second

// WithTimeout returns a context bounded by Timeout.
func WithTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), Timeout)
}

const lockPollInterval = 25 * time.Millisecond

func lockDir() string {
	var candidates []string
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		candidates = append(candidates, dir)
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		candidates = append(candidates, dir)
	}
	for _, dir := range candidates {
		p := filepath.Join(dir, "envbind", "locks")
		if err := os.MkdirAll(p, 0o700); err == nil {
			return p
		}
	}
	// Last resort: per-uid directory inside the temp dir, created 0700.
	p := filepath.Join(os.TempDir(), fmt.Sprintf("envbind-%d-locks", os.Getuid()))
	_ = os.MkdirAll(p, 0o700)
	return p
}

func lockPathFor(service string) string {
	sum := sha256.Sum256([]byte(service))
	name := hex.EncodeToString(sum[:8])
	return filepath.Join(lockDir(), name+".lock")
}

// lockFile takes an advisory lock on path (exclusive when exclusive is true)
// and runs fn. Lock acquisition polls until ctx is done. Symlinks are refused.
func lockFile(ctx context.Context, path string, shared bool, fn func() error) error {
	if path == "" {
		return fn()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("lock dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("lock open: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("lock stat: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("lock path %s is not a regular file", path)
	}
	op := syscall.LOCK_EX | syscall.LOCK_NB
	if shared {
		op = syscall.LOCK_SH | syscall.LOCK_NB
	}
	for {
		err := syscall.Flock(int(f.Fd()), op)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			return fmt.Errorf("lock: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(lockPollInterval):
		}
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
	return fn()
}
