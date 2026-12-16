//go:build linux

package pcm

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// signalSharedEvent publishes a coalescible wakeup. EAGAIN means the eventfd
// counter is already saturated and therefore already readable, so no wakeup
// has been lost. Ring positions, not event counts, remain authoritative.
func signalSharedEvent(descriptor int) error {
	value := uint64(1)
	buffer := unsafe.Slice((*byte)(unsafe.Pointer(&value)), 8)
	for {
		written, err := unix.Write(descriptor, buffer)
		if err == nil {
			if written != len(buffer) {
				return fmt.Errorf("alsa pcm: short shared event write: %d", written)
			}
			return nil
		}
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if errors.Is(err, syscall.EAGAIN) {
			return nil
		}
		return fmt.Errorf("alsa pcm: signal shared event: %w", err)
	}
}

// consumeSharedEvent drains the current coalesced event count. It reports
// false when the nonblocking descriptor has no pending wakeup.
func consumeSharedEvent(descriptor int) (bool, error) {
	var value uint64
	buffer := unsafe.Slice((*byte)(unsafe.Pointer(&value)), 8)
	for {
		read, err := unix.Read(descriptor, buffer)
		if err == nil {
			if read != len(buffer) || value == 0 {
				return false, fmt.Errorf("alsa pcm: invalid shared event read: bytes=%d value=%d", read, value)
			}
			return true, nil
		}
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if errors.Is(err, syscall.EAGAIN) {
			return false, nil
		}
		return false, fmt.Errorf("alsa pcm: consume shared event: %w", err)
	}
}
