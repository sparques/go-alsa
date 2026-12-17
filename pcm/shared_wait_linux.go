//go:build linux

package pcm

import (
	"context"
	"errors"
	"io"
	"syscall"

	"golang.org/x/sys/unix"
)

// waitSharedEvent waits for and consumes one coalesced eventfd wakeup. The
// caller must recheck authoritative ring positions after it returns. Closing
// may be nil when no owner-lifecycle signal is available.
func waitSharedEvent(ctx context.Context, descriptor int, closing <-chan struct{}) error {
	if err := waitSharedReadable(ctx, descriptor, closing); err != nil {
		return err
	}
	if pending, err := consumeSharedEvent(descriptor); err != nil {
		return err
	} else if !pending {
		return syscall.EAGAIN
	}
	return nil
}

func waitSharedReadable(ctx context.Context, descriptor int, closing <-chan struct{}) error {
	wake, err := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		return err
	}
	defer unix.Close(wake)

	done := make(chan struct{})
	wakerDone := make(chan struct{})
	go func() {
		defer close(wakerDone)
		select {
		case <-ctx.Done():
		case <-closing:
		case <-done:
			return
		}
		_ = signalSharedEvent(wake)
	}()

	poll := []unix.PollFd{
		{Fd: int32(descriptor), Events: unix.POLLIN},
		{Fd: int32(wake), Events: unix.POLLIN},
	}
	for {
		_, err = unix.Ppoll(poll, nil, nil)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	close(done)
	<-wakerDone
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-closing:
		return io.ErrClosedPipe
	default:
	}
	if poll[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
		return io.ErrClosedPipe
	}
	return nil
}
