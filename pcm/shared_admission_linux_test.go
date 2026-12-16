//go:build linux

package pcm

import (
	"testing"

	alsa "github.com/sparques/go-alsa"
	"golang.org/x/sys/unix"
)

func testSharedAuthenticator(int, sharedPeerPolicy) (sharedPeerCredentials, error) {
	return sharedPeerCredentials{PID: 10, UID: 20, GID: 30}, nil
}

func TestSharedBrokerAdmission(t *testing.T) {
	parameters := testSharedParameters()
	admission, err := newSharedBrokerAdmission(sharedModeMix, alsa.Playback, 40, parameters, nil)
	if err != nil {
		t.Fatal(err)
	}
	admission.authenticate = testSharedAuthenticator
	sockets := sharedSocketPair(t)
	payload, _ := parameters.marshal(sharedModeMix)
	hello := sharedMessageHeader{Operation: sharedOperationHello, Mode: sharedModeMix, Direction: alsa.Playback, PayloadSize: uint32(len(payload))}
	if err := sendSharedMessage(sockets[0], hello, payload, nil); err != nil {
		t.Fatal(err)
	}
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
	response, err := receiveSharedMessage(sockets[0])
	if err != nil {
		t.Fatal(err)
	}
	defer closeSharedDescriptors(response.Descriptors)
	accepted, err := validateSharedAccept(response, sharedModeMix, alsa.Playback)
	if err != nil || accepted != parameters {
		t.Fatalf("accept = %#v, %v", accepted, err)
	}
	result := <-done
	if result.err != nil || result.client == nil {
		t.Fatalf("admission = %#v, %v", result.client, result.err)
	}
	if result.client.ID != response.Header.ClientID || result.client.Credentials.UID != 20 {
		t.Fatalf("client = %#v", result.client)
	}
	if err := result.client.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSharedBrokerAdmissionShareClaimRollback(t *testing.T) {
	parameters := testSharedParameters()
	admission, err := newSharedBrokerAdmission(sharedModeShare, alsa.Playback, 41, parameters, nil)
	if err != nil {
		t.Fatal(err)
	}
	admission.authenticate = testSharedAuthenticator
	requested := parameters
	requested.FirstChannel, requested.ChannelCount = 1, 1
	payload, _ := requested.marshal(sharedModeShare)
	hello := sharedMessageHeader{Operation: sharedOperationHello, Mode: sharedModeShare, Direction: alsa.Playback, PayloadSize: uint32(len(payload))}
	sockets := sharedSocketPair(t)
	if err := sendSharedMessage(sockets[0], hello, payload, nil); err != nil {
		t.Fatal(err)
	}
	unix.Close(sockets[0])
	if client, err := admission.admit(sockets[1]); err == nil || client != nil {
		t.Fatalf("admission after peer close = %#v, %v", client, err)
	}
	if owner, err := admission.claims.owner(1); err != nil || owner != 0 {
		t.Fatalf("rolled-back channel owner = %d, %v", owner, err)
	}
}

func TestSharedBrokerAdmissionRejectsParametersBeforeAllocation(t *testing.T) {
	parameters := testSharedParameters()
	admission, _ := newSharedBrokerAdmission(sharedModeSnoop, alsa.Capture, 42, parameters, nil)
	admission.authenticate = testSharedAuthenticator
	requested := parameters
	requested.Rate = 44100
	payload, _ := requested.marshal(sharedModeSnoop)
	hello := sharedMessageHeader{Operation: sharedOperationHello, Mode: sharedModeSnoop, Direction: alsa.Capture, PayloadSize: uint32(len(payload))}
	sockets := sharedSocketPair(t)
	if err := sendSharedMessage(sockets[0], hello, payload, nil); err != nil {
		t.Fatal(err)
	}
	if client, err := admission.admit(sockets[1]); err == nil || client != nil {
		t.Fatalf("mismatched admission = %#v, %v", client, err)
	}
}
