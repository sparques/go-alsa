package pcm

import (
	"fmt"
	"sync/atomic"
)

// sharedFrameRing is the in-process executable model for one broker client's
// Q1.31 single-producer/single-consumer frame ring. The producer owns write,
// the consumer owns read, and atomic positions publish copied sample data. Go
// atomics make this safe between goroutines; a mapped cross-process ring needs
// a separately reviewed platform memory-order implementation.
type sharedFrameRing struct {
	channels uint64
	capacity uint64
	mask     uint64
	samples  []int32
	read     atomic.Uint64
	write    atomic.Uint64
}

func (r *sharedFrameRing) ringChannels() int {
	if r == nil {
		return 0
	}
	return int(r.channels)
}

func newSharedFrameRing(channels, capacityFrames int) (*sharedFrameRing, error) {
	if channels <= 0 || channels > maximumRouteChannels {
		return nil, fmt.Errorf("alsa pcm: shared ring channels must be between 1 and %d", maximumRouteChannels)
	}
	if capacityFrames <= 0 || capacityFrames&(capacityFrames-1) != 0 {
		return nil, fmt.Errorf("alsa pcm: shared ring capacity must be a positive power of two")
	}
	if capacityFrames > maximumInt/channels {
		return nil, fmt.Errorf("alsa pcm: shared ring sample size overflows int")
	}
	return &sharedFrameRing{
		channels: uint64(channels), capacity: uint64(capacityFrames), mask: uint64(capacityFrames - 1),
		samples: make([]int32, channels*capacityFrames),
	}, nil
}

func (r *sharedFrameRing) availableRead() uint64 {
	return r.write.Load() - r.read.Load()
}

func (r *sharedFrameRing) availableWrite() uint64 {
	return r.capacity - r.availableRead()
}

// writeFrames copies as many complete source frames as currently fit and
// returns that count. It allocates no memory and must have one producer.
func (r *sharedFrameRing) writeFrames(source []int32) (int, error) {
	if r == nil || r.channels == 0 {
		return 0, fmt.Errorf("alsa pcm: uninitialized shared ring")
	}
	channels := int(r.channels)
	if len(source)%channels != 0 {
		return 0, fmt.Errorf("alsa pcm: shared ring write contains a partial frame")
	}
	read := r.read.Load()
	write := r.write.Load()
	used := write - read
	if used > r.capacity {
		return 0, fmt.Errorf("alsa pcm: corrupt shared ring positions")
	}
	frames := min(uint64(len(source)/channels), r.capacity-used)
	r.copyIn(write, source[:int(frames)*channels])
	r.write.Store(write + frames)
	return int(frames), nil
}

// readFrames copies as many complete available frames as fit in destination
// and returns that count. It allocates no memory and must have one consumer.
func (r *sharedFrameRing) readFrames(destination []int32) (int, error) {
	if r == nil || r.channels == 0 {
		return 0, fmt.Errorf("alsa pcm: uninitialized shared ring")
	}
	channels := int(r.channels)
	if len(destination)%channels != 0 {
		return 0, fmt.Errorf("alsa pcm: shared ring read contains a partial frame")
	}
	read := r.read.Load()
	write := r.write.Load()
	available := write - read
	if available > r.capacity {
		return 0, fmt.Errorf("alsa pcm: corrupt shared ring positions")
	}
	frames := min(uint64(len(destination)/channels), available)
	r.copyOut(read, destination[:int(frames)*channels])
	r.read.Store(read + frames)
	return int(frames), nil
}

func (r *sharedFrameRing) copyIn(position uint64, source []int32) {
	channels := int(r.channels)
	frame := int(position & r.mask)
	firstSamples := min(len(source), (int(r.capacity)-frame)*channels)
	copy(r.samples[frame*channels:], source[:firstSamples])
	copy(r.samples, source[firstSamples:])
}

func (r *sharedFrameRing) copyOut(position uint64, destination []int32) {
	channels := int(r.channels)
	frame := int(position & r.mask)
	firstSamples := min(len(destination), (int(r.capacity)-frame)*channels)
	copy(destination[:firstSamples], r.samples[frame*channels:])
	copy(destination[firstSamples:], r.samples)
}
