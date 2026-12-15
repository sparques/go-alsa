package pcm

import (
	"encoding/binary"
	"fmt"
	"math"

	alsa "github.com/sparques/go-alsa"
)

const (
	sharedRingMagic   = uint32(0x524c5347) // "GSLR" on the wire.
	sharedRingVersion = uint16(1)
	// Metadata, read position, and write position each occupy a separate
	// cache line. Samples begin on a fourth cache-line boundary.
	sharedRingMetadataSize = uint64(64)
	sharedRingReadOffset   = uint64(64)
	sharedRingWriteOffset  = uint64(128)
	sharedRingHeaderSize   = uint64(192)
	sharedMaximumFrames    = uint64(1 << 24)
)

// sharedRingMetadata describes the pointer-free prefix of a mapped client
// ring. Read and write positions occupy their own cache lines in the actual
// mapping; this codec intentionally does not perform cross-process atomics.
type sharedRingMetadata struct {
	Direction  alsa.Stream
	Channels   uint16
	Capacity   uint64
	Generation uint64
	MappedSize uint64
}

func newSharedRingMetadata(direction alsa.Stream, channels int, capacity, generation uint64) (sharedRingMetadata, error) {
	if channels <= 0 || channels > maximumRouteChannels || channels > math.MaxUint16 {
		return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping channels must be between 1 and %d", maximumRouteChannels)
	}
	if capacity == 0 || capacity > sharedMaximumFrames || capacity&(capacity-1) != 0 {
		return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping capacity must be a power of two no greater than %d", sharedMaximumFrames)
	}
	sampleBytes := capacity * uint64(channels) * 4
	if sampleBytes/4/uint64(channels) != capacity || sampleBytes > math.MaxUint64-sharedRingHeaderSize {
		return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping size overflows")
	}
	metadata := sharedRingMetadata{
		Direction: direction, Channels: uint16(channels), Capacity: capacity,
		Generation: generation, MappedSize: sharedRingHeaderSize + sampleBytes,
	}
	if err := metadata.validate(); err != nil {
		return sharedRingMetadata{}, err
	}
	return metadata, nil
}

func (m sharedRingMetadata) marshal(destination []byte) error {
	if uint64(len(destination)) < sharedRingHeaderSize {
		return fmt.Errorf("alsa pcm: shared mapping header buffer has %d bytes, need %d", len(destination), sharedRingHeaderSize)
	}
	if err := m.validate(); err != nil {
		return err
	}
	clear(destination[:sharedRingHeaderSize])
	binary.LittleEndian.PutUint32(destination[0:4], sharedRingMagic)
	binary.LittleEndian.PutUint16(destination[4:6], sharedRingVersion)
	destination[6] = byte(m.Direction)
	binary.LittleEndian.PutUint16(destination[8:10], m.Channels)
	binary.LittleEndian.PutUint64(destination[16:24], m.Capacity)
	binary.LittleEndian.PutUint64(destination[24:32], m.Generation)
	binary.LittleEndian.PutUint64(destination[32:40], m.MappedSize)
	return nil
}

func unmarshalSharedRingMetadata(mapping []byte, expectedGeneration uint64) (sharedRingMetadata, error) {
	if uint64(len(mapping)) < sharedRingHeaderSize {
		return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping has %d bytes, need at least %d", len(mapping), sharedRingHeaderSize)
	}
	if binary.LittleEndian.Uint32(mapping[0:4]) != sharedRingMagic {
		return sharedRingMetadata{}, fmt.Errorf("alsa pcm: invalid shared mapping magic")
	}
	if version := binary.LittleEndian.Uint16(mapping[4:6]); version != sharedRingVersion {
		return sharedRingMetadata{}, fmt.Errorf("alsa pcm: unsupported shared mapping version %d", version)
	}
	for _, value := range mapping[7:8] {
		if value != 0 {
			return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping reserved field is nonzero")
		}
	}
	for _, value := range mapping[10:16] {
		if value != 0 {
			return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping reserved field is nonzero")
		}
	}
	for _, value := range mapping[40:sharedRingMetadataSize] {
		if value != 0 {
			return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping reserved field is nonzero")
		}
	}
	m := sharedRingMetadata{
		Direction: alsa.Stream(mapping[6]), Channels: binary.LittleEndian.Uint16(mapping[8:10]),
		Capacity: binary.LittleEndian.Uint64(mapping[16:24]), Generation: binary.LittleEndian.Uint64(mapping[24:32]),
		MappedSize: binary.LittleEndian.Uint64(mapping[32:40]),
	}
	if err := m.validate(); err != nil {
		return sharedRingMetadata{}, err
	}
	if m.Generation != expectedGeneration {
		return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping generation %d does not match broker generation %d", m.Generation, expectedGeneration)
	}
	if m.MappedSize != uint64(len(mapping)) {
		return sharedRingMetadata{}, fmt.Errorf("alsa pcm: shared mapping declares %d bytes, descriptor has %d", m.MappedSize, len(mapping))
	}
	return m, nil
}

func (m sharedRingMetadata) validate() error {
	if m.Direction != alsa.Playback && m.Direction != alsa.Capture {
		return fmt.Errorf("alsa pcm: invalid shared mapping direction %d", m.Direction)
	}
	if m.Channels == 0 || int(m.Channels) > maximumRouteChannels {
		return fmt.Errorf("alsa pcm: invalid shared mapping channel count %d", m.Channels)
	}
	if m.Capacity == 0 || m.Capacity > sharedMaximumFrames || m.Capacity&(m.Capacity-1) != 0 {
		return fmt.Errorf("alsa pcm: invalid shared mapping capacity %d", m.Capacity)
	}
	if m.Generation == 0 {
		return fmt.Errorf("alsa pcm: shared mapping generation is zero")
	}
	want := sharedRingHeaderSize + m.Capacity*uint64(m.Channels)*4
	if want < sharedRingHeaderSize || m.MappedSize != want {
		return fmt.Errorf("alsa pcm: invalid shared mapping byte length %d, want %d", m.MappedSize, want)
	}
	return nil
}
