package pcm

import (
	"slices"
	"testing"
)

func TestMixInterleavedQ31(t *testing.T) {
	destination := make([]int32, 4)
	sources := [][]int32{
		{1_000_000_000, -1_000_000_000, maxInt32, minInt32},
		{500_000_000, -500_000_000, 1, -1},
		{-250_000_000, 250_000_000, maxInt32, minInt32},
	}
	if err := mixInterleavedQ31(destination, sources); err != nil {
		t.Fatal(err)
	}
	want := []int32{1_250_000_000, -1_250_000_000, maxInt32, minInt32}
	if !slices.Equal(destination, want) {
		t.Fatalf("mixed samples = %v; want %v", destination, want)
	}
}

func TestMixInterleavedQ31SilenceAndValidation(t *testing.T) {
	destination := []int32{1, 2, 3}
	if err := mixInterleavedQ31(destination, nil); err != nil || !slices.Equal(destination, []int32{0, 0, 0}) {
		t.Fatalf("silence mix = %v, %v", destination, err)
	}
	if err := mixInterleavedQ31(destination, [][]int32{{1, 2}}); err == nil {
		t.Fatal("short source succeeded")
	}
}

func TestMixInterleavedQ31Allocations(t *testing.T) {
	destination := make([]int32, 256)
	sources := [][]int32{make([]int32, 256), make([]int32, 256)}
	if allocations := testing.AllocsPerRun(100, func() {
		if err := mixInterleavedQ31(destination, sources); err != nil {
			panic(err)
		}
	}); allocations != 0 {
		t.Fatalf("mix allocations = %v; want 0", allocations)
	}
}
