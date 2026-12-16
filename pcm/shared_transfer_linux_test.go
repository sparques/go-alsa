//go:build linux

package pcm

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	alsa "github.com/sparques/go-alsa"
)

func TestSharedContextWriteBackpressure(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Playback, 1, 2, 30)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	done := make(chan struct {
		frames int
		err    error
	}, 1)
	go func() {
		frames, err := owner.writeFramesContext(t.Context(), []int32{1, 2, 3, 4})
		done <- struct {
			frames int
			err    error
		}{frames, err}
	}()
	if err := owner.waitData(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := make([]int32, 2)
	if frames, err := owner.readFrames(first); err != nil || frames != 2 {
		t.Fatalf("first read = %d, %v", frames, err)
	}
	result := <-done
	if result.err != nil || result.frames != 4 {
		t.Fatalf("write result = %d, %v", result.frames, result.err)
	}
	second := make([]int32, 2)
	if frames, err := owner.readFrames(second); err != nil || frames != 2 {
		t.Fatalf("second read = %d, %v", frames, err)
	}
	if !slices.Equal(append(first, second...), []int32{1, 2, 3, 4}) {
		t.Fatalf("written samples = %v/%v", first, second)
	}
}

func TestSharedContextReadBackpressure(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Capture, 1, 2, 31)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	destination := make([]int32, 4)
	done := make(chan struct {
		frames int
		err    error
	}, 1)
	go func() {
		frames, err := owner.readFramesContext(t.Context(), destination)
		done <- struct {
			frames int
			err    error
		}{frames, err}
	}()
	if _, err := owner.writeFrames([]int32{10, 20}); err != nil {
		t.Fatal(err)
	}
	if err := owner.waitSpace(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.writeFrames([]int32{30, 40}); err != nil {
		t.Fatal(err)
	}
	result := <-done
	if result.err != nil || result.frames != 4 || !slices.Equal(destination, []int32{10, 20, 30, 40}) {
		t.Fatalf("read result = %d, %v, %v", result.frames, result.err, destination)
	}
}

func TestSharedContextTransferCancellationAndClose(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Playback, 1, 2, 32)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.writeFrames([]int32{1, 2}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if frames, err := owner.writeFramesContext(ctx, []int32{3}); frames != 0 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled write = %d, %v", frames, err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	if frames, err := owner.readFramesContext(context.Background(), []int32{0}); frames != 0 || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("closed read = %d, %v", frames, err)
	}
}

func TestSharedContextWriteReportsProgressBeforeCancellation(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Playback, 1, 2, 33)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	frames, err := owner.writeFramesContext(ctx, []int32{1, 2, 3})
	if frames != 2 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("partial canceled write = %d, %v; want 2, deadline exceeded", frames, err)
	}
	output := make([]int32, 2)
	if read, err := owner.readFrames(output); err != nil || read != 2 || !slices.Equal(output, []int32{1, 2}) {
		t.Fatalf("committed output = %d, %v, %v", read, err, output)
	}
}
