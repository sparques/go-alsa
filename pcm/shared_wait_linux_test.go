//go:build linux

package pcm

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	alsa "github.com/sparques/go-alsa"
)

func TestSharedDescriptorWaitDataAndSpace(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Playback, 1, 4, 20)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := owner.writeFrames([]int32{1}); err != nil {
		t.Fatal(err)
	}
	if err := owner.waitData(t.Context()); err != nil {
		t.Fatalf("wait data: %v", err)
	}
	if _, err := owner.readFrames([]int32{0}); err != nil {
		t.Fatal(err)
	}
	if err := owner.waitSpace(t.Context()); err != nil {
		t.Fatalf("wait space: %v", err)
	}
}

func TestSharedDescriptorWaitCancellation(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Capture, 1, 4, 21)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- owner.waitData(ctx) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("wait error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled wait did not return")
	}
}

func TestSharedDescriptorWaitClose(t *testing.T) {
	owner, err := createSharedRingDescriptors(alsa.Capture, 1, 4, 22)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- owner.waitData(context.Background()) }()
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("wait error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("close did not wake wait")
	}
}
