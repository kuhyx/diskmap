package main

import (
	"context"
	"errors"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/kuhyx/diskmap/pc"
)

// untilStopped ends on Ctrl-C and when systemd stops the recorder.
func untilStopped() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
}

// history records the PC, or reads in what other monitors kept of its past.
func history(record bool) error {
	store := pc.Open(pc.DefaultDir())
	if !record {
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 19)
		return store.Import(func(s string) { fmt.Println(s) })
	}
	ok, err := store.Claim()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("another diskmap records already")
	}
	ctx, stop := untilStopped()
	defer stop()
	return pc.Record(ctx, store)
}
