//go:build linux

package pcm

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestSharedEventCoalescing(t *testing.T) {
	descriptor, err := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(descriptor)
	if pending, err := consumeSharedEvent(descriptor); err != nil || pending {
		t.Fatalf("empty event = %t, %v", pending, err)
	}
	if err := signalSharedEvent(descriptor); err != nil {
		t.Fatal(err)
	}
	if err := signalSharedEvent(descriptor); err != nil {
		t.Fatal(err)
	}
	if pending, err := consumeSharedEvent(descriptor); err != nil || !pending {
		t.Fatalf("signaled event = %t, %v", pending, err)
	}
	if pending, err := consumeSharedEvent(descriptor); err != nil || pending {
		t.Fatalf("drained event = %t, %v", pending, err)
	}
}

func TestSharedEventInvalidDescriptor(t *testing.T) {
	if err := signalSharedEvent(-1); err == nil {
		t.Fatal("invalid event signal succeeded")
	}
	if _, err := consumeSharedEvent(-1); err == nil {
		t.Fatal("invalid event consume succeeded")
	}
}
