package delivery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// LockPane uses the same namespace for all configurations of the local user.
// Lock the directory itself. Replacing its marker cannot split the lock,
// and a nonempty directory cannot be removed or overwritten by rename.
func LockPane(ctx context.Context, server, pane uint64) (*os.File, error) {
	uid := os.Geteuid()
	dir := fmt.Sprintf("/tmp/agent-mcp-locks-%d", uid)
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || int(info.Sys().(*syscall.Stat_t).Uid) != uid {
		return nil, errors.New("unsafe delivery lock directory")
	}
	path := filepath.Join(dir, fmt.Sprintf("pane-%d-%d", server, pane))
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			held, e := f.Stat()
			current, cerr := os.Lstat(path)
			if e == nil && cerr == nil && os.SameFile(held, current) && ctx.Err() == nil {
				marker, e := os.OpenFile(filepath.Join(path, "keep"), os.O_CREATE|os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
				if e != nil {
					f.Close()
					return nil, e
				}
				marker.Close()
				return f, nil
			}
			err = errors.New("invalid delivery lock")
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Millisecond):
		}
	}
	f.Close()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return nil, fmt.Errorf("delivery lock unavailable: %w", err)
}
