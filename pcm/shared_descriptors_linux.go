//go:build linux

package pcm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"syscall"

	alsa "github.com/sparques/go-alsa"
	"golang.org/x/sys/unix"
)

// sharedRingDescriptors owns one anonymous mapped ring and the eventfds used
// to signal readable data and reclaimed space. Descriptor transfer duplicates
// these descriptors, so closing this owner cannot invalidate a client copy.
type sharedRingDescriptors struct {
	mu       sync.Mutex
	memoryFD int
	dataFD   int
	spaceFD  int
	mapping  []byte
	ring     *sharedMappedRing
	closing  chan struct{}
	closeSig sync.Once
}

func (d *sharedRingDescriptors) ringChannels() int {
	if d == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ring == nil {
		return 0
	}
	return d.ring.ringChannels()
}

func createSharedRingDescriptors(direction alsa.Stream, channels int, capacity, generation uint64) (*sharedRingDescriptors, error) {
	metadata, err := newSharedRingMetadata(direction, channels, capacity, generation)
	if err != nil {
		return nil, err
	}
	owner := &sharedRingDescriptors{memoryFD: -1, dataFD: -1, spaceFD: -1, closing: make(chan struct{})}
	defer func() {
		if err != nil {
			_ = owner.Close()
		}
	}()
	owner.memoryFD, err = unix.MemfdCreate("go-alsa-pcm-ring", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	if err != nil {
		return nil, fmt.Errorf("alsa pcm: create shared ring memory: %w", err)
	}
	if err = unix.Ftruncate(owner.memoryFD, int64(metadata.MappedSize)); err != nil {
		return nil, fmt.Errorf("alsa pcm: size shared ring memory: %w", err)
	}
	if _, err = unix.FcntlInt(uintptr(owner.memoryFD), unix.F_ADD_SEALS, unix.F_SEAL_GROW|unix.F_SEAL_SHRINK|unix.F_SEAL_SEAL); err != nil {
		return nil, fmt.Errorf("alsa pcm: seal shared ring memory: %w", err)
	}
	owner.mapping, err = unix.Mmap(owner.memoryFD, 0, int(metadata.MappedSize), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("alsa pcm: map shared ring memory: %w", err)
	}
	if err = metadata.marshal(owner.mapping); err != nil {
		return nil, err
	}
	owner.ring, err = openSharedMappedRing(owner.mapping, generation)
	if err != nil {
		return nil, err
	}
	owner.dataFD, err = unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("alsa pcm: create shared ring data event: %w", err)
	}
	owner.spaceFD, err = unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("alsa pcm: create shared ring space event: %w", err)
	}
	return owner, nil
}

func (d *sharedRingDescriptors) descriptorNumbers() ([3]int, error) {
	if d == nil {
		return [3]int{}, fmt.Errorf("alsa pcm: uninitialized shared ring descriptors")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.memoryFD < 0 || d.dataFD < 0 || d.spaceFD < 0 {
		return [3]int{}, fmt.Errorf("alsa pcm: shared ring descriptors are closed")
	}
	return [3]int{d.memoryFD, d.dataFD, d.spaceFD}, nil
}

// writeFrames publishes samples and signals readable data. A nonzero frame
// count is returned even if notification fails after the ring position was
// committed, allowing callers to account for consumed input correctly.
func (d *sharedRingDescriptors) writeFrames(source []int32) (int, error) {
	if d == nil {
		return 0, fmt.Errorf("alsa pcm: uninitialized shared ring descriptors")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ring == nil || d.dataFD < 0 {
		return 0, fmt.Errorf("alsa pcm: shared ring descriptors are closed")
	}
	frames, err := d.ring.writeFrames(source)
	if err != nil || frames == 0 {
		return frames, err
	}
	if err := signalSharedEvent(d.dataFD); err != nil {
		return frames, fmt.Errorf("alsa pcm: notify shared ring data: %w", err)
	}
	return frames, nil
}

// readFrames reclaims samples and signals newly available space. A nonzero
// frame count is returned even if notification fails after the read position
// was committed.
func (d *sharedRingDescriptors) readFrames(destination []int32) (int, error) {
	if d == nil {
		return 0, fmt.Errorf("alsa pcm: uninitialized shared ring descriptors")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ring == nil || d.spaceFD < 0 {
		return 0, fmt.Errorf("alsa pcm: shared ring descriptors are closed")
	}
	frames, err := d.ring.readFrames(destination)
	if err != nil || frames == 0 {
		return frames, err
	}
	if err := signalSharedEvent(d.spaceFD); err != nil {
		return frames, fmt.Errorf("alsa pcm: notify shared ring space: %w", err)
	}
	return frames, nil
}

func (d *sharedRingDescriptors) waitData(ctx context.Context) error {
	return d.waitEvent(ctx, true)
}

func (d *sharedRingDescriptors) waitSpace(ctx context.Context) error {
	return d.waitEvent(ctx, false)
}

func (d *sharedRingDescriptors) waitEvent(ctx context.Context, data bool) error {
	if d == nil {
		return fmt.Errorf("alsa pcm: uninitialized shared ring descriptors")
	}
	d.mu.Lock()
	descriptor := d.spaceFD
	if data {
		descriptor = d.dataFD
	}
	if descriptor < 0 {
		d.mu.Unlock()
		return io.ErrClosedPipe
	}
	duplicate, err := unix.FcntlInt(uintptr(descriptor), unix.F_DUPFD_CLOEXEC, 0)
	closing := d.closing
	d.mu.Unlock()
	if err != nil {
		return fmt.Errorf("alsa pcm: duplicate shared event: %w", err)
	}
	defer unix.Close(duplicate)
	return waitSharedEvent(ctx, duplicate, closing)
}

// writeFramesContext writes every complete source frame unless cancellation,
// close, or an I/O failure intervenes. It returns frames already committed to
// the ring together with any later error.
func (d *sharedRingDescriptors) writeFramesContext(ctx context.Context, source []int32) (int, error) {
	channels := d.ringChannels()
	if channels == 0 {
		return 0, io.ErrClosedPipe
	}
	if len(source)%channels != 0 {
		return 0, fmt.Errorf("alsa pcm: shared contextual write contains a partial frame")
	}
	totalFrames := len(source) / channels
	for completed := 0; completed < totalFrames; {
		if err := ctx.Err(); err != nil {
			return completed, err
		}
		frames, err := d.writeFrames(source[completed*channels:])
		completed += frames
		if err != nil {
			return completed, err
		}
		if completed == totalFrames {
			return completed, nil
		}
		if err := d.waitSpace(ctx); err != nil && !errors.Is(err, syscall.EAGAIN) {
			return completed, err
		}
	}
	return totalFrames, nil
}

// readFramesContext fills destination with complete frames unless
// cancellation, close, or an I/O failure intervenes. It returns frames already
// reclaimed from the ring together with any later error.
func (d *sharedRingDescriptors) readFramesContext(ctx context.Context, destination []int32) (int, error) {
	channels := d.ringChannels()
	if channels == 0 {
		return 0, io.ErrClosedPipe
	}
	if len(destination)%channels != 0 {
		return 0, fmt.Errorf("alsa pcm: shared contextual read contains a partial frame")
	}
	totalFrames := len(destination) / channels
	for completed := 0; completed < totalFrames; {
		if err := ctx.Err(); err != nil {
			return completed, err
		}
		frames, err := d.readFrames(destination[completed*channels:])
		completed += frames
		if err != nil {
			return completed, err
		}
		if completed == totalFrames {
			return completed, nil
		}
		if err := d.waitData(ctx); err != nil && !errors.Is(err, syscall.EAGAIN) {
			return completed, err
		}
	}
	return totalFrames, nil
}

func (d *sharedRingDescriptors) Close() error {
	if d == nil {
		return nil
	}
	d.closeSig.Do(func() { close(d.closing) })
	d.mu.Lock()
	defer d.mu.Unlock()
	var errs []error
	if d.mapping != nil {
		if err := unix.Munmap(d.mapping); err != nil {
			errs = append(errs, fmt.Errorf("unmap shared ring: %w", err))
		}
		d.mapping = nil
		d.ring = nil
	}
	for _, descriptor := range []*int{&d.spaceFD, &d.dataFD, &d.memoryFD} {
		if *descriptor >= 0 {
			if err := unix.Close(*descriptor); err != nil {
				errs = append(errs, err)
			}
			*descriptor = -1
		}
	}
	return errors.Join(errs...)
}
