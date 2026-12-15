//go:build linux

package pcm

import (
	"fmt"

	"golang.org/x/sys/unix"
)

type sharedMessage struct {
	Header      sharedMessageHeader
	Payload     []byte
	Descriptors []int
}

func sendSharedMessage(socket int, header sharedMessageHeader, payload []byte, descriptors []int) error {
	if len(payload) > sharedMaximumPayload {
		return fmt.Errorf("alsa pcm: shared message payload %d exceeds limit %d", len(payload), sharedMaximumPayload)
	}
	if len(descriptors) > sharedMaximumDescriptors {
		return fmt.Errorf("alsa pcm: shared message descriptor count %d exceeds limit %d", len(descriptors), sharedMaximumDescriptors)
	}
	if header.PayloadSize != uint32(len(payload)) || int(header.Descriptors) != len(descriptors) {
		return fmt.Errorf("alsa pcm: shared message header does not match payload or descriptors")
	}
	packet := make([]byte, sharedProtocolHeaderSize+len(payload))
	if err := header.marshal(packet); err != nil {
		return err
	}
	copy(packet[sharedProtocolHeaderSize:], payload)
	var control []byte
	if len(descriptors) != 0 {
		control = unix.UnixRights(descriptors...)
	}
	written, err := unix.SendmsgN(socket, packet, control, nil, unix.MSG_NOSIGNAL)
	if err != nil {
		return fmt.Errorf("alsa pcm: send shared message: %w", err)
	}
	if written != len(packet) {
		return fmt.Errorf("alsa pcm: short shared message write: %d of %d bytes", written, len(packet))
	}
	return nil
}

func receiveSharedMessage(socket int) (message sharedMessage, err error) {
	packet := make([]byte, sharedProtocolHeaderSize+sharedMaximumPayload)
	control := make([]byte, unix.CmsgSpace(sharedMaximumDescriptors*4))
	bytesRead, controlRead, flags, _, err := unix.Recvmsg(socket, packet, control, unix.MSG_CMSG_CLOEXEC)
	if err != nil {
		return sharedMessage{}, fmt.Errorf("alsa pcm: receive shared message: %w", err)
	}
	if flags&(unix.MSG_TRUNC|unix.MSG_CTRUNC) != 0 {
		return sharedMessage{}, fmt.Errorf("alsa pcm: truncated shared message")
	}
	if bytesRead < sharedProtocolHeaderSize {
		return sharedMessage{}, fmt.Errorf("alsa pcm: shared message has %d bytes, need at least %d", bytesRead, sharedProtocolHeaderSize)
	}
	message.Header, err = unmarshalSharedMessageHeader(packet[:sharedProtocolHeaderSize])
	if err != nil {
		return sharedMessage{}, err
	}
	if bytesRead != sharedProtocolHeaderSize+int(message.Header.PayloadSize) {
		return sharedMessage{}, fmt.Errorf("alsa pcm: shared message has %d payload bytes, header declares %d", bytesRead-sharedProtocolHeaderSize, message.Header.PayloadSize)
	}
	defer func() {
		if err != nil {
			closeSharedDescriptors(message.Descriptors)
			message = sharedMessage{}
		}
	}()
	if controlRead != 0 {
		controlMessages, parseErr := unix.ParseSocketControlMessage(control[:controlRead])
		if parseErr != nil {
			err = fmt.Errorf("alsa pcm: parse shared message control data: %w", parseErr)
			return
		}
		for _, controlMessage := range controlMessages {
			rights, rightsErr := unix.ParseUnixRights(&controlMessage)
			if rightsErr != nil {
				err = fmt.Errorf("alsa pcm: parse shared message descriptors: %w", rightsErr)
				return
			}
			message.Descriptors = append(message.Descriptors, rights...)
		}
	}
	if len(message.Descriptors) != int(message.Header.Descriptors) {
		err = fmt.Errorf("alsa pcm: shared message received %d descriptors, header declares %d", len(message.Descriptors), message.Header.Descriptors)
		return
	}
	message.Payload = append([]byte(nil), packet[sharedProtocolHeaderSize:bytesRead]...)
	return message, nil
}

func closeSharedDescriptors(descriptors []int) {
	for _, descriptor := range descriptors {
		_ = unix.Close(descriptor)
	}
}
