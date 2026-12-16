package pcm

import (
	"testing"

	alsa "github.com/sparques/go-alsa"
)

func testSharedParameters() sharedStreamParameters {
	return sharedStreamParameters{Rate: 48000, Channels: 2, PeriodFrames: 480, Capacity: 4096}
}

func TestValidateSharedHello(t *testing.T) {
	payload, err := testSharedParameters().marshal(sharedModeMix)
	if err != nil {
		t.Fatal(err)
	}
	message := sharedMessage{Header: sharedMessageHeader{
		Operation: sharedOperationHello, Mode: sharedModeMix, Direction: alsa.Playback,
		PayloadSize: uint32(len(payload)),
	}, Payload: payload}
	parameters, err := validateSharedHello(message)
	if err != nil || parameters != testSharedParameters() {
		t.Fatalf("hello = %#v, %v", parameters, err)
	}
	invalid := []sharedMessage{message, message, message, message}
	invalid[0].Header.Generation = 1
	invalid[1].Header.ClientID = 1
	invalid[2].Header.Descriptors, invalid[2].Descriptors = 1, []int{3}
	invalid[3].Header.PayloadSize, invalid[3].Payload = 0, nil
	for index, candidate := range invalid {
		if _, err := validateSharedHello(candidate); err == nil {
			t.Errorf("invalid hello %d succeeded", index)
		}
	}
}

func TestValidateSharedAccept(t *testing.T) {
	payload, _ := testSharedParameters().marshal(sharedModeSnoop)
	message := sharedMessage{Header: sharedMessageHeader{
		Operation: sharedOperationAccept, Mode: sharedModeSnoop, Direction: alsa.Capture,
		PayloadSize: uint32(len(payload)), Generation: 2, ClientID: 3, Descriptors: 3,
	}, Payload: payload, Descriptors: []int{4, 5, 6}}
	if _, err := validateSharedAccept(message, sharedModeSnoop, alsa.Capture); err != nil {
		t.Fatal(err)
	}
	message.Header.ClientID = 0
	if _, err := validateSharedAccept(message, sharedModeSnoop, alsa.Capture); err == nil {
		t.Fatal("zero-client accept succeeded")
	}
}

func TestValidateSharedTerminal(t *testing.T) {
	message := sharedMessage{Header: sharedMessageHeader{
		Operation: sharedOperationDisconnect, Mode: sharedModeMix, Direction: alsa.Playback,
		Generation: 2, ClientID: 3,
	}}
	if err := validateSharedTerminal(message, sharedOperationDisconnect, 2, 3); err != nil {
		t.Fatal(err)
	}
	message.Header.Descriptors, message.Descriptors = 1, []int{4}
	if err := validateSharedTerminal(message, sharedOperationDisconnect, 2, 3); err == nil {
		t.Fatal("descriptor-bearing disconnect succeeded")
	}
}
