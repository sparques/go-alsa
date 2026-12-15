package pcm

import (
	"encoding/binary"
	"testing"

	alsa "github.com/sparques/go-alsa"
)

func TestSharedMessageHeaderRoundTrip(t *testing.T) {
	want := sharedMessageHeader{
		Operation: sharedOperationAccept, Mode: sharedModeMix, Direction: alsa.Playback,
		PayloadSize: 1234, Generation: 55, ClientID: 89, Descriptors: 2,
	}
	encoded := make([]byte, sharedProtocolHeaderSize)
	if err := want.marshal(encoded); err != nil {
		t.Fatal(err)
	}
	got, err := unmarshalSharedMessageHeader(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("decoded header = %#v; want %#v", got, want)
	}
}

func TestSharedMessageHeaderRejectsMalformedInput(t *testing.T) {
	valid := sharedMessageHeader{Operation: sharedOperationHello, Mode: sharedModeSnoop, Direction: alsa.Capture}
	encoded := make([]byte, sharedProtocolHeaderSize)
	if err := valid.marshal(encoded); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func([]byte)
	}{
		{"short", func(value []byte) { value[0] = 0 }},
		{"magic", func(value []byte) { binary.LittleEndian.PutUint32(value[0:4], 0) }},
		{"version", func(value []byte) { binary.LittleEndian.PutUint16(value[4:6], 2) }},
		{"operation", func(value []byte) { binary.LittleEndian.PutUint16(value[6:8], 99) }},
		{"mode", func(value []byte) { value[8] = 99 }},
		{"direction", func(value []byte) { value[9] = 99 }},
		{"descriptors", func(value []byte) { value[10] = sharedMaximumDescriptors + 1 }},
		{"reserved", func(value []byte) { value[11] = 1 }},
		{"payload", func(value []byte) { binary.LittleEndian.PutUint32(value[12:16], sharedMaximumPayload+1) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := append([]byte(nil), encoded...)
			test.mutate(candidate)
			if test.name == "short" {
				candidate = candidate[:sharedProtocolHeaderSize-1]
			}
			if _, err := unmarshalSharedMessageHeader(candidate); err == nil {
				t.Fatal("malformed header succeeded")
			}
		})
	}
}

func TestSharedMessageHeaderSemanticValidation(t *testing.T) {
	tests := []sharedMessageHeader{
		{Operation: sharedOperationHello, Mode: sharedModeMix, Direction: alsa.Capture},
		{Operation: sharedOperationHello, Mode: sharedModeSnoop, Direction: alsa.Playback},
		{Operation: sharedOperationAccept, Mode: sharedModeShare, Direction: alsa.Playback},
	}
	for _, header := range tests {
		if err := header.marshal(make([]byte, sharedProtocolHeaderSize)); err == nil {
			t.Fatalf("invalid header %#v succeeded", header)
		}
	}
}

func FuzzSharedMessageHeader(f *testing.F) {
	seed := make([]byte, sharedProtocolHeaderSize)
	_ = (sharedMessageHeader{Operation: sharedOperationHello, Mode: sharedModeMix, Direction: alsa.Playback}).marshal(seed)
	f.Add(seed)
	f.Fuzz(func(t *testing.T, input []byte) {
		header, err := unmarshalSharedMessageHeader(input)
		if err != nil {
			return
		}
		encoded := make([]byte, sharedProtocolHeaderSize)
		if err := header.marshal(encoded); err != nil {
			t.Fatalf("accepted header cannot be encoded: %v", err)
		}
	})
}
