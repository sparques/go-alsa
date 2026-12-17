//go:build linux

package pcm

import (
	"errors"
	"fmt"
	"sync"

	alsa "github.com/sparques/go-alsa"
	"golang.org/x/sys/unix"
)

type sharedClientConnection struct {
	Mode        sharedMode
	Direction   alsa.Stream
	Generation  uint64
	ClientID    uint64
	Parameters  sharedStreamParameters
	Descriptors *sharedRingDescriptors
	closeOnce   sync.Once
	closeErr    error
	disconnect  sync.Once
	disconnErr  error
}

// Disconnect sends the terminal control message and closes the mapped client
// resources. It is idempotent. Local resources are closed even if signaling
// the broker fails.
func (c *sharedClientConnection) Disconnect(socket int) error {
	if c == nil {
		return nil
	}
	c.disconnect.Do(func() {
		header := sharedMessageHeader{
			Operation: sharedOperationDisconnect, Mode: c.Mode, Direction: c.Direction,
			Generation: c.Generation, ClientID: c.ClientID,
		}
		c.disconnErr = errors.Join(sendSharedMessage(socket, header, nil, nil), c.Close())
	})
	return c.disconnErr
}

func (c *sharedClientConnection) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		if c.Descriptors != nil {
			c.closeErr = c.Descriptors.Close()
			c.Descriptors = nil
		}
	})
	return c.closeErr
}

// negotiateSharedClient performs a handshake on an already connected Unix
// sequenced-packet socket. Socket ownership remains with the caller.
func negotiateSharedClient(socket int, mode sharedMode, direction alsa.Stream, requested sharedStreamParameters) (*sharedClientConnection, error) {
	payload, err := requested.marshal(mode)
	if err != nil {
		return nil, err
	}
	hello := sharedMessageHeader{
		Operation: sharedOperationHello, Mode: mode, Direction: direction,
		PayloadSize: uint32(len(payload)),
	}
	if err := sendSharedMessage(socket, hello, payload, nil); err != nil {
		return nil, err
	}
	response, err := receiveSharedMessage(socket)
	if err != nil {
		return nil, err
	}
	defer func() {
		if response.Descriptors != nil {
			closeSharedDescriptors(response.Descriptors)
		}
	}()
	accepted, err := validateSharedAccept(response, mode, direction)
	if err != nil {
		return nil, err
	}
	if accepted != requested {
		return nil, fmt.Errorf("alsa pcm: shared broker accepted parameters differ from request")
	}
	descriptors, err := adoptSharedRingDescriptors(response.Descriptors, response.Header.Generation, direction, accepted)
	if err != nil {
		return nil, err
	}
	response.Descriptors = nil
	return &sharedClientConnection{
		Mode: mode, Direction: direction,
		Generation: response.Header.Generation, ClientID: response.Header.ClientID,
		Parameters: accepted, Descriptors: descriptors,
	}, nil
}

// adoptSharedRingDescriptors takes ownership of memory/data/space descriptors.
func adoptSharedRingDescriptors(numbers []int, generation uint64, direction alsa.Stream, parameters sharedStreamParameters) (owner *sharedRingDescriptors, err error) {
	if len(numbers) != 3 {
		return nil, fmt.Errorf("alsa pcm: shared ring adoption requires three descriptors")
	}
	owned := append([]int(nil), numbers...)
	defer func() {
		if err != nil {
			closeSharedDescriptors(owned)
		}
	}()
	var stat unix.Stat_t
	if err := unix.Fstat(owned[0], &stat); err != nil {
		return nil, fmt.Errorf("alsa pcm: stat shared ring memory: %w", err)
	}
	if stat.Size < int64(sharedRingHeaderSize) || uint64(stat.Size) > uint64(maximumInt) {
		return nil, fmt.Errorf("alsa pcm: invalid shared ring descriptor size %d", stat.Size)
	}
	seals, err := unix.FcntlInt(uintptr(owned[0]), unix.F_GET_SEALS, 0)
	if err != nil {
		return nil, fmt.Errorf("alsa pcm: inspect shared ring seals: %w", err)
	}
	requiredSeals := unix.F_SEAL_GROW | unix.F_SEAL_SHRINK | unix.F_SEAL_SEAL
	if seals&requiredSeals != requiredSeals {
		return nil, fmt.Errorf("alsa pcm: shared ring memory lacks required seals")
	}
	mapping, err := unix.Mmap(owned[0], 0, int(stat.Size), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("alsa pcm: map accepted shared ring: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, unix.Munmap(mapping))
		}
	}()
	ring, err := openSharedMappedRing(mapping, generation)
	if err != nil {
		return nil, err
	}
	if ring.metadata.Direction != direction || ring.metadata.Channels != parameters.Channels || ring.metadata.Capacity != parameters.Capacity {
		return nil, fmt.Errorf("alsa pcm: accepted shared mapping differs from stream parameters")
	}
	owner = &sharedRingDescriptors{
		memoryFD: owned[0], dataFD: owned[1], spaceFD: owned[2], mapping: mapping, ring: ring,
		closing: make(chan struct{}),
	}
	owned = nil
	return owner, nil
}
