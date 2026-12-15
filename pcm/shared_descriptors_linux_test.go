//go:build linux

package pcm

import (
	"errors"
	"syscall"
	"testing"

	alsa "github.com/sparques/go-alsa"
	"golang.org/x/sys/unix"
)

func TestSharedRingDescriptors(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Playback, 2, 8, 42)
	if err != nil {
		t.Fatal(err)
	}
	descriptors, err := owner.descriptorNumbers()
	if err != nil {
		t.Fatal(err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(descriptors[0], &stat); err != nil {
		t.Fatal(err)
	}
	if uint64(stat.Size) != owner.ring.metadata.MappedSize {
		t.Fatalf("memory size = %d; want %d", stat.Size, owner.ring.metadata.MappedSize)
	}
	seals, err := unix.FcntlInt(uintptr(descriptors[0]), unix.F_GET_SEALS, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantSeals := unix.F_SEAL_GROW | unix.F_SEAL_SHRINK | unix.F_SEAL_SEAL
	if seals&wantSeals != wantSeals {
		t.Fatalf("seals = %#x; missing %#x", seals, wantSeals)
	}
	if err := unix.Ftruncate(descriptors[0], stat.Size+1); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("grow sealed memory = %v; want EPERM", err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := owner.descriptorNumbers(); err == nil {
		t.Fatal("closed descriptors returned")
	}
	for _, descriptor := range descriptors {
		if err := unix.Fstat(descriptor, &stat); !errors.Is(err, syscall.EBADF) {
			t.Fatalf("fstat closed descriptor %d = %v; want EBADF", descriptor, err)
		}
	}
}

func TestSharedRingDescriptorsTransferMapping(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Capture, 1, 4, 7)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	descriptors, _ := owner.descriptorNumbers()
	duplicate, err := unix.Dup(descriptors[0])
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(duplicate)
	mapping, err := unix.Mmap(duplicate, 0, len(owner.mapping), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Munmap(mapping)
	peer, err := openSharedMappedRing(mapping, 7)
	if err != nil {
		t.Fatal(err)
	}
	if frames, err := owner.ring.writeFrames([]int32{123}); err != nil || frames != 1 {
		t.Fatalf("owner write = %d, %v", frames, err)
	}
	got := []int32{0}
	if frames, err := peer.readFrames(got); err != nil || frames != 1 || got[0] != 123 {
		t.Fatalf("peer read = %d, %v, %v", frames, err, got)
	}
}
