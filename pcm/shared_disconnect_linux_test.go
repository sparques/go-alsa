//go:build linux

package pcm

import (
	"testing"

	alsa "github.com/sparques/go-alsa"
	"golang.org/x/sys/unix"
)

func TestSharedProtocolDisconnectReleasesClaim(t *testing.T) {
	parameters := testSharedParameters()
	admission, err := newSharedBrokerAdmission(sharedModeShare, alsa.Playback, 60, parameters, nil)
	if err != nil {
		t.Fatal(err)
	}
	admission.authenticate = testSharedAuthenticator
	requested := parameters
	requested.FirstChannel, requested.ChannelCount = 1, 1
	sockets := sharedSocketPair(t)
	clientReady := make(chan *sharedBrokerClient, 1)
	disconnected := make(chan error, 1)
	go func() {
		client, err := admission.admit(sockets[1])
		if err != nil {
			disconnected <- err
			return
		}
		clientReady <- client
		disconnected <- admission.disconnect(sockets[1], client)
	}()
	connection, err := negotiateSharedClient(sockets[0], sharedModeShare, alsa.Playback, requested)
	if err != nil {
		t.Fatal(err)
	}
	brokerClient := <-clientReady
	if owner, err := admission.claims.owner(1); err != nil || owner != brokerClient.ID {
		t.Fatalf("claimed owner = %d, %v; want %d", owner, err, brokerClient.ID)
	}
	if err := connection.Disconnect(sockets[0]); err != nil {
		t.Fatal(err)
	}
	if err := connection.Disconnect(sockets[0]); err != nil {
		t.Fatalf("second disconnect: %v", err)
	}
	if err := <-disconnected; err != nil {
		t.Fatal(err)
	}
	if owner, err := admission.claims.owner(1); err != nil || owner != 0 {
		t.Fatalf("released owner = %d, %v", owner, err)
	}
}

func TestSharedAbruptDisconnectClosesBrokerClient(t *testing.T) {
	parameters := testSharedParameters()
	admission, _ := newSharedBrokerAdmission(sharedModeMix, alsa.Playback, 61, parameters, nil)
	admission.authenticate = testSharedAuthenticator
	sockets := sharedSocketPair(t)
	clientReady := make(chan *sharedBrokerClient, 1)
	disconnected := make(chan error, 1)
	go func() {
		client, err := admission.admit(sockets[1])
		if err != nil {
			disconnected <- err
			return
		}
		clientReady <- client
		disconnected <- admission.disconnect(sockets[1], client)
	}()
	connection, err := negotiateSharedClient(sockets[0], sharedModeMix, alsa.Playback, parameters)
	if err != nil {
		t.Fatal(err)
	}
	brokerClient := <-clientReady
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	if err := unix.Close(sockets[0]); err != nil {
		t.Fatal(err)
	}
	if err := <-disconnected; err == nil {
		t.Fatal("abrupt disconnect succeeded without a protocol error")
	}
	if brokerClient.Descriptors != nil {
		t.Fatal("abrupt disconnect retained broker descriptors")
	}
}
