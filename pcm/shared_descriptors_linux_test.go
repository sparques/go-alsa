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

func TestSharedRingDescriptorsSignalProgress(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Playback, 2, 4, 11)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if frames, err := owner.writeFrames([]int32{1, 2, 3, 4}); err != nil || frames != 2 {
		t.Fatalf("write = %d, %v", frames, err)
	}
	if pending, err := consumeSharedEvent(owner.dataFD); err != nil || !pending {
		t.Fatalf("data event = %t, %v", pending, err)
	}
	if frames, err := owner.writeFrames(nil); err != nil || frames != 0 {
		t.Fatalf("empty write = %d, %v", frames, err)
	}
	if pending, err := consumeSharedEvent(owner.dataFD); err != nil || pending {
		t.Fatalf("empty-write data event = %t, %v", pending, err)
	}
	output := make([]int32, 4)
	if frames, err := owner.readFrames(output); err != nil || frames != 2 {
		t.Fatalf("read = %d, %v", frames, err)
	}
	if pending, err := consumeSharedEvent(owner.spaceFD); err != nil || !pending {
		t.Fatalf("space event = %t, %v", pending, err)
	}
	if frames, err := owner.readFrames(output); err != nil || frames != 0 {
		t.Fatalf("empty read = %d, %v", frames, err)
	}
	if pending, err := consumeSharedEvent(owner.spaceFD); err != nil || pending {
		t.Fatalf("empty-read space event = %t, %v", pending, err)
	}
}

func TestSharedRingDescriptorsOperationsAfterClose(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Capture, 1, 4, 12)
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.writeFrames([]int32{1}); err == nil {
		t.Fatal("write after close succeeded")
	}
	if _, err := owner.readFrames([]int32{0}); err == nil {
		t.Fatal("read after close succeeded")
	}
}

func TestSharedServiceDescriptorNotifications(t *testing.T) {
	playback, err := createSharedRingDescriptors(alsa.Playback, 1, 4, 13)
	if err != nil {
		t.Fatal(err)
	}
	defer playback.Close()
	if _, err := playback.writeFrames([]int32{100, 200}); err != nil {
		t.Fatal(err)
	}
	if _, err := consumeSharedEvent(playback.dataFD); err != nil {
		t.Fatal(err)
	}
	destination := make([]int32, 2)
	if err := serviceSharedMixPeriod(destination, 1, []*sharedRingDescriptors{playback}, [][]int32{make([]int32, 2)}, make([]int, 1)); err != nil {
		t.Fatal(err)
	}
	if pending, err := consumeSharedEvent(playback.spaceFD); err != nil || !pending {
		t.Fatalf("playback space event = %t, %v", pending, err)
	}

	capture, err := createSharedRingDescriptors(alsa.Capture, 1, 4, 14)
	if err != nil {
		t.Fatal(err)
	}
	defer capture.Close()
	if err := serviceSharedCapturePeriod([]int32{300, 400}, 1, []*sharedRingDescriptors{capture}, make([]int, 1), make([]int, 1)); err != nil {
		t.Fatal(err)
	}
	if pending, err := consumeSharedEvent(capture.dataFD); err != nil || !pending {
		t.Fatalf("capture data event = %t, %v", pending, err)
	}
}
