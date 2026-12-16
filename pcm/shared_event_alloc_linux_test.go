//go:build linux && !race

package pcm

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestSharedEventAllocations(t *testing.T) {
	descriptor, err := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(descriptor)
	if allocations := testing.AllocsPerRun(100, func() {
		if err := signalSharedEvent(descriptor); err != nil {
			panic(err)
		}
		if pending, err := consumeSharedEvent(descriptor); err != nil || !pending {
			panic("event was not consumed")
		}
	}); allocations != 0 {
		t.Fatalf("shared event allocations = %v; want 0", allocations)
	}
}
