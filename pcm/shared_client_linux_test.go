//go:build linux

package pcm

import (
	"slices"
	"testing"

	alsa "github.com/sparques/go-alsa"
	"golang.org/x/sys/unix"
)

func TestSharedClientNegotiationAndMapping(t *testing.T) {
	parameters := testSharedParameters()
	admission, err := newSharedBrokerAdmission(sharedModeMix, alsa.Playback, 50, parameters, nil)
	if err != nil {
		t.Fatal(err)
	}
	admission.authenticate = testSharedAuthenticator
	sockets := sharedSocketPair(t)
	done := make(chan struct {
		client *sharedBrokerClient
		err    error
	}, 1)
	go func() {
		client, err := admission.admit(sockets[1])
		done <- struct {
			client *sharedBrokerClient
			err    error
		}{client, err}
	}()
	connection, err := negotiateSharedClient(sockets[0], sharedModeMix, alsa.Playback, parameters)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	result := <-done
	if result.err != nil {
		t.Fatal(result.err)
	}
	defer result.client.Close()
	if connection.Generation != 50 || connection.ClientID != result.client.ID {
		t.Fatalf("connection identity = %d/%d", connection.Generation, connection.ClientID)
	}
	want := []int32{1, 2, 3, 4}
	if frames, err := connection.Descriptors.writeFrames(want); err != nil || frames != 2 {
		t.Fatalf("client write = %d, %v", frames, err)
	}
	got := make([]int32, 4)
	if frames, err := result.client.Descriptors.readFrames(got); err != nil || frames != 2 || !slices.Equal(got, want) {
		t.Fatalf("broker read = %d, %v, %v", frames, err, got)
	}
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	if err := connection.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestAdoptSharedRingDescriptorsRejectsUnsealedMemory(t *testing.T) {
	metadata, err := newSharedRingMetadata(alsa.Playback, 1, 4, 51)
	if err != nil {
		t.Fatal(err)
	}
	memory, err := unix.MemfdCreate("go-alsa-unsealed-test", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Ftruncate(memory, int64(metadata.MappedSize)); err != nil {
		t.Fatal(err)
	}
	data, _ := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	space, _ := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if owner, err := adoptSharedRingDescriptors([]int{memory, data, space}, 51, alsa.Playback, sharedStreamParameters{Channels: 1, Capacity: 4}); err == nil || owner != nil {
		t.Fatalf("unsealed adoption = %#v, %v", owner, err)
	}
	var stat unix.Stat_t
	for _, descriptor := range []int{memory, data, space} {
		if err := unix.Fstat(descriptor, &stat); err == nil {
			t.Fatalf("rejected descriptor %d remained open", descriptor)
		}
	}
}
