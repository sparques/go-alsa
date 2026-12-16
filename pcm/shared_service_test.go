package pcm

import (
	"slices"
	"testing"
)

func TestServiceSharedMixPeriod(t *testing.T) {
	first, _ := newSharedFrameRing(2, 8)
	second, _ := newSharedFrameRing(2, 8)
	if _, err := first.writeFrames([]int32{100, 200, 300, 400, 500, 600}); err != nil {
		t.Fatal(err)
	}
	if _, err := second.writeFrames([]int32{10, 20, 30, 40}); err != nil {
		t.Fatal(err)
	}
	destination := make([]int32, 4*2)
	scratch := [][]int32{make([]int32, len(destination)), make([]int32, len(destination))}
	consumed := make([]int, 2)
	if err := serviceSharedMixPeriod(destination, 2, []*sharedFrameRing{first, second}, scratch, consumed); err != nil {
		t.Fatal(err)
	}
	want := []int32{110, 220, 330, 440, 500, 600, 0, 0}
	if !slices.Equal(destination, want) || !slices.Equal(consumed, []int{3, 2}) {
		t.Fatalf("mixed period = %v, consumed %v; want %v, [3 2]", destination, consumed, want)
	}
	if first.availableRead() != 0 || second.availableRead() != 0 {
		t.Fatalf("unconsumed frames = %d/%d", first.availableRead(), second.availableRead())
	}
}

func TestServiceSharedMixPeriodSaturationAndEmptyClients(t *testing.T) {
	first, _ := newSharedFrameRing(1, 4)
	second, _ := newSharedFrameRing(1, 4)
	first.writeFrames([]int32{maxInt32, minInt32})
	second.writeFrames([]int32{1, -1})
	destination := make([]int32, 3)
	scratch := [][]int32{make([]int32, 3), make([]int32, 3)}
	consumed := make([]int, 2)
	if err := serviceSharedMixPeriod(destination, 1, []*sharedFrameRing{first, second}, scratch, consumed); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(destination, []int32{maxInt32, minInt32, 0}) {
		t.Fatalf("saturated period = %v", destination)
	}
	if err := serviceSharedMixPeriod(destination, 1, []*sharedFrameRing{first, second}, scratch, consumed); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(destination, []int32{0, 0, 0}) || !slices.Equal(consumed, []int{0, 0}) {
		t.Fatalf("empty period = %v, consumed %v", destination, consumed)
	}
}

func TestServiceSharedMixPeriodValidatesBeforeConsumption(t *testing.T) {
	ring, _ := newSharedFrameRing(2, 4)
	ring.writeFrames([]int32{1, 2})
	destination := make([]int32, 4)
	if err := serviceSharedMixPeriod(destination, 2, []*sharedFrameRing{ring}, [][]int32{{1}}, make([]int, 1)); err == nil {
		t.Fatal("short scratch succeeded")
	}
	if ring.availableRead() != 1 {
		t.Fatalf("validation consumed ring; available = %d", ring.availableRead())
	}
}

func TestServiceSharedMixPeriodAllocations(t *testing.T) {
	first, _ := newSharedFrameRing(2, 8)
	second, _ := newSharedFrameRing(2, 8)
	input := make([]int32, 8)
	destination := make([]int32, 8)
	clients := []*sharedFrameRing{first, second}
	scratch := [][]int32{make([]int32, 8), make([]int32, 8)}
	consumed := make([]int, 2)
	if allocations := testing.AllocsPerRun(100, func() {
		first.writeFrames(input)
		second.writeFrames(input)
		if err := serviceSharedMixPeriod(destination, 2, clients, scratch, consumed); err != nil {
			panic(err)
		}
	}); allocations != 0 {
		t.Fatalf("service allocations = %v; want 0", allocations)
	}
}

func TestServiceSharedCapturePeriodIndependentClients(t *testing.T) {
	fast, _ := newSharedFrameRing(2, 8)
	slow, _ := newSharedFrameRing(2, 4)
	slow.writeFrames([]int32{90, 91, 92, 93, 94, 95, 96, 97})
	old := make([]int32, 4)
	slow.readFrames(old) // Leave two old frames and room for two new frames.
	source := []int32{0, 10, 1, 11, 2, 12, 3, 13}
	written, dropped := make([]int, 2), make([]int, 2)
	if err := serviceSharedCapturePeriod(source, 2, []*sharedFrameRing{fast, slow}, written, dropped); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(written, []int{4, 2}) || !slices.Equal(dropped, []int{0, 2}) {
		t.Fatalf("capture progress = written %v dropped %v", written, dropped)
	}
	fastOutput := make([]int32, len(source))
	if frames, err := fast.readFrames(fastOutput); err != nil || frames != 4 || !slices.Equal(fastOutput, source) {
		t.Fatalf("fast output = %d, %v, %v", frames, err, fastOutput)
	}
	slowOutput := make([]int32, 8)
	wantSlow := []int32{94, 95, 96, 97, 0, 10, 1, 11}
	if frames, err := slow.readFrames(slowOutput); err != nil || frames != 4 || !slices.Equal(slowOutput, wantSlow) {
		t.Fatalf("slow output = %d, %v, %v; want %v", frames, err, slowOutput, wantSlow)
	}
}

func TestServiceSharedCapturePeriodValidatesBeforePublish(t *testing.T) {
	ring, _ := newSharedFrameRing(2, 4)
	if err := serviceSharedCapturePeriod([]int32{1, 2}, 2, []*sharedFrameRing{ring, nil}, make([]int, 2), make([]int, 2)); err == nil {
		t.Fatal("nil capture client succeeded")
	}
	if ring.availableRead() != 0 {
		t.Fatalf("validation published %d frames", ring.availableRead())
	}
}

func TestServiceSharedCapturePeriodAllocations(t *testing.T) {
	first, _ := newSharedFrameRing(2, 8)
	second, _ := newSharedFrameRing(2, 8)
	source := make([]int32, 8)
	clients := []*sharedFrameRing{first, second}
	written, dropped := make([]int, 2), make([]int, 2)
	output := make([]int32, 8)
	if allocations := testing.AllocsPerRun(100, func() {
		if err := serviceSharedCapturePeriod(source, 2, clients, written, dropped); err != nil {
			panic(err)
		}
		first.readFrames(output)
		second.readFrames(output)
	}); allocations != 0 {
		t.Fatalf("capture service allocations = %v; want 0", allocations)
	}
}
