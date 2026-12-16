package pcm

import (
	"fmt"
	"sync/atomic"
	"unsafe"
)

// sharedMappedRing operates directly on a validated shared-memory mapping.
// The mapping has one producer and one consumer, which may live in different
// processes. Go's sequentially consistent atomics provide the publication and
// reclamation ordering required by the shared PCM protocol on supported
// little-endian Linux architectures.
type sharedMappedRing struct {
	mapping  []byte
	metadata sharedRingMetadata
	read     *uint64
	write    *uint64
	samples  []int32
}

func (r *sharedMappedRing) ringChannels() int {
	if r == nil {
		return 0
	}
	return int(r.metadata.Channels)
}

func openSharedMappedRing(mapping []byte, expectedGeneration uint64) (*sharedMappedRing, error) {
	metadata, err := unmarshalSharedRingMetadata(mapping, expectedGeneration)
	if err != nil {
		return nil, err
	}
	if !nativeLittleEndian() {
		return nil, fmt.Errorf("alsa pcm: shared mappings require a little-endian architecture")
	}
	read := (*uint64)(unsafe.Pointer(&mapping[sharedRingReadOffset]))
	write := (*uint64)(unsafe.Pointer(&mapping[sharedRingWriteOffset]))
	sampleBytes := mapping[sharedRingHeaderSize:]
	samples := unsafe.Slice((*int32)(unsafe.Pointer(&sampleBytes[0])), len(sampleBytes)/4)
	ring := &sharedMappedRing{mapping: mapping, metadata: metadata, read: read, write: write, samples: samples}
	if _, _, err := ring.positions(); err != nil {
		return nil, err
	}
	return ring, nil
}

func nativeLittleEndian() bool {
	value := uint16(1)
	return *(*byte)(unsafe.Pointer(&value)) == 1
}

func (r *sharedMappedRing) positions() (read, write uint64, err error) {
	if r == nil || r.read == nil || r.write == nil {
		return 0, 0, fmt.Errorf("alsa pcm: uninitialized shared mapped ring")
	}
	read = atomic.LoadUint64(r.read)
	write = atomic.LoadUint64(r.write)
	if write < read || write-read > r.metadata.Capacity {
		return 0, 0, fmt.Errorf("alsa pcm: corrupt shared mapping positions")
	}
	return read, write, nil
}

func (r *sharedMappedRing) availableRead() (uint64, error) {
	read, write, err := r.positions()
	return write - read, err
}

func (r *sharedMappedRing) availableWrite() (uint64, error) {
	read, write, err := r.positions()
	return r.metadata.Capacity - (write - read), err
}

func (r *sharedMappedRing) writeFrames(source []int32) (int, error) {
	if r == nil || r.metadata.Channels == 0 {
		return 0, fmt.Errorf("alsa pcm: uninitialized shared mapped ring")
	}
	channels := int(r.metadata.Channels)
	if len(source)%channels != 0 {
		return 0, fmt.Errorf("alsa pcm: shared mapping write contains a partial frame")
	}
	read, write, err := r.positions()
	if err != nil {
		return 0, err
	}
	frames := min(uint64(len(source)/channels), r.metadata.Capacity-(write-read))
	r.copyIn(write, source[:int(frames)*channels])
	atomic.StoreUint64(r.write, write+frames)
	return int(frames), nil
}

func (r *sharedMappedRing) readFrames(destination []int32) (int, error) {
	if r == nil || r.metadata.Channels == 0 {
		return 0, fmt.Errorf("alsa pcm: uninitialized shared mapped ring")
	}
	channels := int(r.metadata.Channels)
	if len(destination)%channels != 0 {
		return 0, fmt.Errorf("alsa pcm: shared mapping read contains a partial frame")
	}
	read, write, err := r.positions()
	if err != nil {
		return 0, err
	}
	frames := min(uint64(len(destination)/channels), write-read)
	r.copyOut(read, destination[:int(frames)*channels])
	atomic.StoreUint64(r.read, read+frames)
	return int(frames), nil
}

func (r *sharedMappedRing) copyIn(position uint64, source []int32) {
	channels := int(r.metadata.Channels)
	frame := int(position & (r.metadata.Capacity - 1))
	first := min(len(source), (int(r.metadata.Capacity)-frame)*channels)
	copy(r.samples[frame*channels:], source[:first])
	copy(r.samples, source[first:])
}

func (r *sharedMappedRing) copyOut(position uint64, destination []int32) {
	channels := int(r.metadata.Channels)
	frame := int(position & (r.metadata.Capacity - 1))
	first := min(len(destination), (int(r.metadata.Capacity)-frame)*channels)
	copy(destination[:first], r.samples[frame*channels:])
	copy(destination[first:], r.samples)
}
