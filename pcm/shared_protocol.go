package pcm

import (
	"encoding/binary"
	"fmt"

	alsa "github.com/sparques/go-alsa"
)

const (
	sharedProtocolMagic      = uint32(0x414c5347) // "GSLA" on the wire.
	sharedProtocolVersion    = uint16(1)
	sharedProtocolHeaderSize = 32
	sharedMaximumPayload     = 64 << 10
	sharedMaximumDescriptors = 4
)

type sharedOperation uint16

const (
	sharedOperationHello sharedOperation = iota + 1
	sharedOperationAccept
	sharedOperationReject
	sharedOperationDisconnect
)

type sharedMode uint8

const (
	sharedModeMix sharedMode = iota + 1
	sharedModeSnoop
	sharedModeShare
)

type sharedMessageHeader struct {
	Operation   sharedOperation
	Mode        sharedMode
	Direction   alsa.Stream
	PayloadSize uint32
	Generation  uint64
	ClientID    uint64
	Descriptors uint8
}

type sharedMessage struct {
	Header      sharedMessageHeader
	Payload     []byte
	Descriptors []int
}

func (h sharedMessageHeader) marshal(destination []byte) error {
	if len(destination) < sharedProtocolHeaderSize {
		return fmt.Errorf("alsa pcm: shared protocol header buffer has %d bytes, need %d", len(destination), sharedProtocolHeaderSize)
	}
	if err := h.validate(); err != nil {
		return err
	}
	binary.LittleEndian.PutUint32(destination[0:4], sharedProtocolMagic)
	binary.LittleEndian.PutUint16(destination[4:6], sharedProtocolVersion)
	binary.LittleEndian.PutUint16(destination[6:8], uint16(h.Operation))
	destination[8] = byte(h.Mode)
	destination[9] = byte(h.Direction)
	destination[10] = h.Descriptors
	destination[11] = 0
	binary.LittleEndian.PutUint32(destination[12:16], h.PayloadSize)
	binary.LittleEndian.PutUint64(destination[16:24], h.Generation)
	binary.LittleEndian.PutUint64(destination[24:32], h.ClientID)
	return nil
}

func unmarshalSharedMessageHeader(source []byte) (sharedMessageHeader, error) {
	if len(source) < sharedProtocolHeaderSize {
		return sharedMessageHeader{}, fmt.Errorf("alsa pcm: shared protocol header has %d bytes, need %d", len(source), sharedProtocolHeaderSize)
	}
	if binary.LittleEndian.Uint32(source[0:4]) != sharedProtocolMagic {
		return sharedMessageHeader{}, fmt.Errorf("alsa pcm: invalid shared protocol magic")
	}
	if version := binary.LittleEndian.Uint16(source[4:6]); version != sharedProtocolVersion {
		return sharedMessageHeader{}, fmt.Errorf("alsa pcm: unsupported shared protocol version %d", version)
	}
	if source[11] != 0 {
		return sharedMessageHeader{}, fmt.Errorf("alsa pcm: shared protocol reserved field is nonzero")
	}
	h := sharedMessageHeader{
		Operation: sharedOperation(binary.LittleEndian.Uint16(source[6:8])),
		Mode:      sharedMode(source[8]), Direction: alsa.Stream(source[9]), Descriptors: source[10],
		PayloadSize: binary.LittleEndian.Uint32(source[12:16]),
		Generation:  binary.LittleEndian.Uint64(source[16:24]), ClientID: binary.LittleEndian.Uint64(source[24:32]),
	}
	if err := h.validate(); err != nil {
		return sharedMessageHeader{}, err
	}
	return h, nil
}

func (h sharedMessageHeader) validate() error {
	if h.Operation < sharedOperationHello || h.Operation > sharedOperationDisconnect {
		return fmt.Errorf("alsa pcm: invalid shared protocol operation %d", h.Operation)
	}
	if h.Mode < sharedModeMix || h.Mode > sharedModeShare {
		return fmt.Errorf("alsa pcm: invalid shared protocol mode %d", h.Mode)
	}
	if h.Direction != alsa.Playback && h.Direction != alsa.Capture {
		return fmt.Errorf("alsa pcm: invalid shared protocol direction %d", h.Direction)
	}
	if h.Mode == sharedModeMix && h.Direction != alsa.Playback {
		return fmt.Errorf("alsa pcm: shared mix requires playback direction")
	}
	if h.Mode == sharedModeSnoop && h.Direction != alsa.Capture {
		return fmt.Errorf("alsa pcm: shared snoop requires capture direction")
	}
	if h.PayloadSize > sharedMaximumPayload {
		return fmt.Errorf("alsa pcm: shared protocol payload %d exceeds limit %d", h.PayloadSize, sharedMaximumPayload)
	}
	if h.Descriptors > sharedMaximumDescriptors {
		return fmt.Errorf("alsa pcm: shared protocol descriptor count %d exceeds limit %d", h.Descriptors, sharedMaximumDescriptors)
	}
	if h.Operation != sharedOperationHello && h.Generation == 0 {
		return fmt.Errorf("alsa pcm: shared protocol generation is zero")
	}
	return nil
}
