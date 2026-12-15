package pcm

import (
	"runtime"
	"slices"
	"testing"
)

func TestSharedFrameRingWrapAndPartialTransfers(t *testing.T) {
	ring, err := newSharedFrameRing(2, 4)
	if err != nil {
		t.Fatal(err)
	}
	if frames, err := ring.writeFrames([]int32{0, 10, 1, 11, 2, 12}); err != nil || frames != 3 {
		t.Fatalf("first write = %d, %v", frames, err)
	}
	first := make([]int32, 4)
	if frames, err := ring.readFrames(first); err != nil || frames != 2 || !slices.Equal(first, []int32{0, 10, 1, 11}) {
		t.Fatalf("first read = %d, %v, %v", frames, err, first)
	}
	if frames, err := ring.writeFrames([]int32{3, 13, 4, 14, 5, 15, 6, 16}); err != nil || frames != 3 {
		t.Fatalf("wrapped write = %d, %v", frames, err)
	}
	second := make([]int32, 8)
	if frames, err := ring.readFrames(second); err != nil || frames != 4 || !slices.Equal(second, []int32{2, 12, 3, 13, 4, 14, 5, 15}) {
		t.Fatalf("wrapped read = %d, %v, %v", frames, err, second)
	}
	if ring.availableRead() != 0 || ring.availableWrite() != 4 {
		t.Fatalf("ring availability = read %d, write %d", ring.availableRead(), ring.availableWrite())
	}
}

func TestSharedFrameRingValidation(t *testing.T) {
	for _, test := range [][2]int{{0, 8}, {2, 0}, {2, 3}} {
		if _, err := newSharedFrameRing(test[0], test[1]); err == nil {
			t.Errorf("newSharedFrameRing(%d, %d) succeeded", test[0], test[1])
		}
	}
	ring, _ := newSharedFrameRing(2, 8)
	if _, err := ring.writeFrames([]int32{1}); err == nil {
		t.Fatal("partial write frame succeeded")
	}
	if _, err := ring.readFrames([]int32{1}); err == nil {
		t.Fatal("partial read frame succeeded")
	}
}

func TestSharedFrameRingConcurrent(t *testing.T) {
	const frames = 100_000
	ring, err := newSharedFrameRing(2, 64)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		buffer := make([]int32, 16*2)
		for produced := 0; produced < frames; {
			chunk := min(16, frames-produced)
			for frame := 0; frame < chunk; frame++ {
				value := int32(produced + frame)
				buffer[frame*2], buffer[frame*2+1] = value, -value
			}
			written, writeErr := ring.writeFrames(buffer[:chunk*2])
			if writeErr != nil {
				done <- writeErr
				return
			}
			produced += written
			if written == 0 {
				runtime.Gosched()
			}
		}
		done <- nil
	}()
	buffer := make([]int32, 17*2)
	for consumed := 0; consumed < frames; {
		read, err := ring.readFrames(buffer)
		if err != nil {
			t.Fatal(err)
		}
		for frame := 0; frame < read; frame++ {
			value := int32(consumed + frame)
			if buffer[frame*2] != value || buffer[frame*2+1] != -value {
				t.Fatalf("frame %d = %d/%d", consumed+frame, buffer[frame*2], buffer[frame*2+1])
			}
		}
		consumed += read
		if read == 0 {
			runtime.Gosched()
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSharedFrameRingAllocations(t *testing.T) {
	ring, _ := newSharedFrameRing(2, 8)
	input, output := make([]int32, 8), make([]int32, 8)
	if allocations := testing.AllocsPerRun(100, func() {
		if _, err := ring.writeFrames(input); err != nil {
			panic(err)
		}
		if _, err := ring.readFrames(output); err != nil {
			panic(err)
		}
	}); allocations != 0 {
		t.Fatalf("ring allocations = %v; want 0", allocations)
	}
}
