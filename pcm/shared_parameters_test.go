package pcm

import (
	"encoding/binary"
	"testing"
)

func TestSharedStreamParametersRoundTrip(t *testing.T) {
	want := sharedStreamParameters{Rate: 48000, Channels: 8, PeriodFrames: 256, Capacity: 1024, FirstChannel: 2, ChannelCount: 2}
	encoded, err := want.marshal(sharedModeShare)
	if err != nil {
		t.Fatal(err)
	}
	got, err := unmarshalSharedStreamParameters(encoded, sharedModeShare)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("parameters = %#v; want %#v", got, want)
	}
}

func TestSharedStreamParametersValidation(t *testing.T) {
	valid := sharedStreamParameters{Rate: 48000, Channels: 2, PeriodFrames: 4, Capacity: 8}
	tests := []sharedStreamParameters{
		{Rate: 999, Channels: 2, PeriodFrames: 4, Capacity: 8},
		{Rate: 48000, Channels: 0, PeriodFrames: 4, Capacity: 8},
		{Rate: 48000, Channels: 2, PeriodFrames: 0, Capacity: 8},
		{Rate: 48000, Channels: 2, PeriodFrames: 9, Capacity: 8},
		{Rate: 48000, Channels: 2, PeriodFrames: 4, Capacity: 7},
	}
	for _, parameters := range tests {
		if _, err := parameters.marshal(sharedModeMix); err == nil {
			t.Fatalf("invalid parameters %#v accepted", parameters)
		}
	}
	valid.FirstChannel, valid.ChannelCount = 1, 2
	if _, err := valid.marshal(sharedModeShare); err == nil {
		t.Fatal("out-of-range channel assignment accepted")
	}
	if _, err := valid.marshal(sharedModeMix); err == nil {
		t.Fatal("mix channel assignment accepted")
	}
}

func TestSharedStreamParametersRejectReserved(t *testing.T) {
	parameters := sharedStreamParameters{Rate: 48000, Channels: 2, PeriodFrames: 4, Capacity: 8}
	encoded, _ := parameters.marshal(sharedModeMix)
	encoded[12] = 1
	if _, err := unmarshalSharedStreamParameters(encoded, sharedModeMix); err == nil {
		t.Fatal("nonzero reserved byte accepted")
	}
	encoded[12] = 0
	binary.LittleEndian.PutUint64(encoded[16:24], 3)
	if _, err := unmarshalSharedStreamParameters(encoded, sharedModeMix); err == nil {
		t.Fatal("non-power-of-two capacity accepted")
	}
}

func FuzzSharedStreamParameters(f *testing.F) {
	seed, _ := (sharedStreamParameters{Rate: 48000, Channels: 2, PeriodFrames: 4, Capacity: 8}).marshal(sharedModeMix)
	f.Add(seed)
	f.Fuzz(func(t *testing.T, encoded []byte) {
		parameters, err := unmarshalSharedStreamParameters(encoded, sharedModeMix)
		if err != nil {
			return
		}
		if err := parameters.validate(sharedModeMix); err != nil {
			t.Fatalf("decoded invalid parameters: %v", err)
		}
	})
}
