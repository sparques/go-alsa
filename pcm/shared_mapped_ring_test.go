package pcm

import (
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	alsa "github.com/sparques/go-alsa"
)

func newTestSharedMappedRing(t *testing.T, channels int, capacity uint64) (*sharedMappedRing, []byte) {
	t.Helper()
	metadata, err := newSharedRingMetadata(alsa.Playback, channels, capacity, 9)
	if err != nil {
		t.Fatal(err)
	}
	mapping := make([]byte, metadata.MappedSize)
	if err := metadata.marshal(mapping); err != nil {
		t.Fatal(err)
	}
	ring, err := openSharedMappedRing(mapping, 9)
	if err != nil {
		t.Fatal(err)
	}
	return ring, mapping
}

func TestSharedMappedRingWraparound(t *testing.T) {
	ring, _ := newTestSharedMappedRing(t, 2, 4)
	first := []int32{1, 2, 3, 4, 5, 6}
	if frames, err := ring.writeFrames(first); err != nil || frames != 3 {
		t.Fatalf("first write = %d, %v", frames, err)
	}
	discard := make([]int32, 4)
	if frames, err := ring.readFrames(discard); err != nil || frames != 2 {
		t.Fatalf("first read = %d, %v", frames, err)
	}
	second := []int32{7, 8, 9, 10, 11, 12}
	if frames, err := ring.writeFrames(second); err != nil || frames != 3 {
		t.Fatalf("wrapped write = %d, %v", frames, err)
	}
	got := make([]int32, 8)
	if frames, err := ring.readFrames(got); err != nil || frames != 4 {
		t.Fatalf("wrapped read = %d, %v", frames, err)
	}
	want := append(first[4:], second...)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("samples = %v; want %v", got, want)
	}
}

func TestSharedMappedRingRejectsCorruptPositions(t *testing.T) {
	ring, _ := newTestSharedMappedRing(t, 1, 4)
	atomic.StoreUint64(ring.read, 5)
	atomic.StoreUint64(ring.write, 4)
	if _, err := ring.availableRead(); err == nil {
		t.Fatal("backward positions accepted")
	}
	atomic.StoreUint64(ring.read, 0)
	atomic.StoreUint64(ring.write, 5)
	if _, err := ring.availableWrite(); err == nil {
		t.Fatal("over-capacity positions accepted")
	}
}

func TestSharedMappedRingConcurrent(t *testing.T) {
	ring, _ := newTestSharedMappedRing(t, 1, 64)
	const total = 10000
	var wait sync.WaitGroup
	wait.Add(2)
	go func() {
		defer wait.Done()
		for value := int32(0); value < total; {
			written, err := ring.writeFrames([]int32{value})
			if err != nil {
				t.Errorf("write: %v", err)
				return
			}
			if written == 1 {
				value++
			}
		}
	}()
	go func() {
		defer wait.Done()
		buffer := []int32{0}
		for want := int32(0); want < total; {
			read, err := ring.readFrames(buffer)
			if err != nil {
				t.Errorf("read: %v", err)
				return
			}
			if read == 1 {
				if buffer[0] != want {
					t.Errorf("sample = %d; want %d", buffer[0], want)
					return
				}
				want++
			}
		}
	}()
	wait.Wait()
}

func TestSharedServiceMappedRings(t *testing.T) {
	playback, _ := newTestSharedMappedRing(t, 2, 8)
	if _, err := playback.writeFrames([]int32{100, 200, 300, 400}); err != nil {
		t.Fatal(err)
	}
	destination := make([]int32, 6)
	if err := serviceSharedMixPeriod(destination, 2, []*sharedMappedRing{playback}, [][]int32{make([]int32, 6)}, make([]int, 1)); err != nil {
		t.Fatal(err)
	}
	wantPlayback := []int32{100, 200, 300, 400, 0, 0}
	if !reflect.DeepEqual(destination, wantPlayback) {
		t.Fatalf("mapped playback period = %v; want %v", destination, wantPlayback)
	}

	first, _ := newTestSharedMappedRing(t, 2, 8)
	second, _ := newTestSharedMappedRing(t, 2, 2)
	source := []int32{1, 2, 3, 4, 5, 6}
	written, dropped := make([]int, 2), make([]int, 2)
	if err := serviceSharedCapturePeriod(source, 2, []*sharedMappedRing{first, second}, written, dropped); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(written, []int{3, 2}) || !reflect.DeepEqual(dropped, []int{0, 1}) {
		t.Fatalf("mapped capture progress = written %v dropped %v", written, dropped)
	}
}
