package main

import (
	"context"
	"homelab-agent/internal/sysx"

	"time"
)

func cmdOutputTimeout(d time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return sysx.Command(ctx, name, args...).Output()
}

func cmdCombinedTimeout(d time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return sysx.Command(ctx, name, args...).CombinedOutput()
}

func cmdRunTimeout(d time.Duration, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return sysx.Command(ctx, name, args...).Run()
}
