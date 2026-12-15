package pcm

import (
	"encoding/binary"
	"fmt"
)

const sharedParametersSize = 32

type sharedStreamParameters struct {
	Rate         uint32
	Channels     uint16
	PeriodFrames uint32
	Capacity     uint64
	FirstChannel uint16
	ChannelCount uint16
}

func (p sharedStreamParameters) validate(mode sharedMode) error {
	if p.Rate < 1000 || p.Rate > 768000 {
		return fmt.Errorf("alsa pcm: invalid shared sample rate %d", p.Rate)
	}
	if p.Channels == 0 || int(p.Channels) > maximumRouteChannels {
		return fmt.Errorf("alsa pcm: invalid shared channel count %d", p.Channels)
	}
	if p.PeriodFrames == 0 || uint64(p.PeriodFrames) > p.Capacity {
		return fmt.Errorf("alsa pcm: invalid shared period size %d", p.PeriodFrames)
	}
	if p.Capacity == 0 || p.Capacity > sharedMaximumFrames || p.Capacity&(p.Capacity-1) != 0 {
		return fmt.Errorf("alsa pcm: invalid shared ring capacity %d", p.Capacity)
	}
	if mode == sharedModeShare {
		if p.ChannelCount == 0 || uint32(p.FirstChannel)+uint32(p.ChannelCount) > uint32(p.Channels) {
			return fmt.Errorf("alsa pcm: invalid shared channel assignment %d+%d of %d", p.FirstChannel, p.ChannelCount, p.Channels)
		}
	} else if p.FirstChannel != 0 || p.ChannelCount != 0 {
		return fmt.Errorf("alsa pcm: channel assignment is only valid for shared-channel mode")
	}
	return nil
}

func (p sharedStreamParameters) marshal(mode sharedMode) ([]byte, error) {
	if err := p.validate(mode); err != nil {
		return nil, err
	}
	encoded := make([]byte, sharedParametersSize)
	binary.LittleEndian.PutUint32(encoded[0:4], p.Rate)
	binary.LittleEndian.PutUint16(encoded[4:6], p.Channels)
	binary.LittleEndian.PutUint32(encoded[8:12], p.PeriodFrames)
	binary.LittleEndian.PutUint64(encoded[16:24], p.Capacity)
	binary.LittleEndian.PutUint16(encoded[24:26], p.FirstChannel)
	binary.LittleEndian.PutUint16(encoded[26:28], p.ChannelCount)
	return encoded, nil
}

func unmarshalSharedStreamParameters(encoded []byte, mode sharedMode) (sharedStreamParameters, error) {
	if len(encoded) != sharedParametersSize {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared parameters have %d bytes, need %d", len(encoded), sharedParametersSize)
	}
	for _, index := range []int{6, 7, 12, 13, 14, 15, 28, 29, 30, 31} {
		if encoded[index] != 0 {
			return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared parameters reserved field is nonzero")
		}
	}
	p := sharedStreamParameters{
		Rate: binary.LittleEndian.Uint32(encoded[0:4]), Channels: binary.LittleEndian.Uint16(encoded[4:6]),
		PeriodFrames: binary.LittleEndian.Uint32(encoded[8:12]), Capacity: binary.LittleEndian.Uint64(encoded[16:24]),
		FirstChannel: binary.LittleEndian.Uint16(encoded[24:26]), ChannelCount: binary.LittleEndian.Uint16(encoded[26:28]),
	}
	if err := p.validate(mode); err != nil {
		return sharedStreamParameters{}, err
	}
	return p, nil
}
