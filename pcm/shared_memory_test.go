package pcm

import (
	"encoding/binary"
	"testing"

	alsa "github.com/sparques/go-alsa"
)

func TestSharedRingMetadataRoundTrip(t *testing.T) {
	want, err := newSharedRingMetadata(alsa.Playback, 2, 1024, 77)
	if err != nil {
		t.Fatal(err)
	}
	mapping := make([]byte, want.MappedSize)
	if err := want.marshal(mapping); err != nil {
		t.Fatal(err)
	}
	got, err := unmarshalSharedRingMetadata(mapping, 77)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("decoded metadata = %#v; want %#v", got, want)
	}
}

func TestSharedRingMetadataValidation(t *testing.T) {
	for _, test := range []struct{ channels, capacity int }{{0, 8}, {2, 0}, {2, 3}} {
		if _, err := newSharedRingMetadata(alsa.Playback, test.channels, uint64(test.capacity), 1); err == nil {
			t.Fatalf("newSharedRingMetadata(%d, %d) succeeded", test.channels, test.capacity)
		}
	}
	metadata, _ := newSharedRingMetadata(alsa.Capture, 1, 8, 3)
	mapping := make([]byte, metadata.MappedSize)
	if err := metadata.marshal(mapping); err != nil {
		t.Fatal(err)
	}
	if _, err := unmarshalSharedRingMetadata(mapping, 4); err == nil {
		t.Fatal("generation mismatch succeeded")
	}
	short := mapping[:len(mapping)-1]
	if _, err := unmarshalSharedRingMetadata(short, 3); err == nil {
		t.Fatal("truncated mapping succeeded")
	}
	binary.LittleEndian.PutUint64(mapping[32:40], uint64(len(mapping)-4))
	if _, err := unmarshalSharedRingMetadata(mapping, 3); err == nil {
		t.Fatal("incorrect declared size succeeded")
	}
}

func FuzzSharedRingMetadata(f *testing.F) {
	metadata, _ := newSharedRingMetadata(alsa.Playback, 2, 8, 1)
	seed := make([]byte, metadata.MappedSize)
	_ = metadata.marshal(seed)
	f.Add(seed)
	f.Fuzz(func(t *testing.T, mapping []byte) {
		decoded, err := unmarshalSharedRingMetadata(mapping, 1)
		if err != nil {
			return
		}
		if decoded.MappedSize != uint64(len(mapping)) {
			t.Fatalf("accepted mapping size = %d, actual = %d", decoded.MappedSize, len(mapping))
		}
	})
}
