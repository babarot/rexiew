//go:build unix

package flock

import (
	"context"
	"os"
	"time"
)

func lockDir(ctx context.Context, dir string, wait time.Duration) (unlock func(), err error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	return take(ctx, f, wait)
}
