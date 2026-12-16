package pcm

import (
	"fmt"

	alsa "github.com/sparques/go-alsa"
)

func validateSharedHello(message sharedMessage) (sharedStreamParameters, error) {
	header := message.Header
	if header.Operation != sharedOperationHello {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared handshake expected hello, got operation %d", header.Operation)
	}
	if header.Generation != 0 || header.ClientID != 0 {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared hello must not select a generation or client id")
	}
	if header.Descriptors != 0 || len(message.Descriptors) != 0 {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared hello must not carry descriptors")
	}
	if header.PayloadSize != sharedParametersSize || len(message.Payload) != sharedParametersSize {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared hello must carry exactly %d parameter bytes", sharedParametersSize)
	}
	return unmarshalSharedStreamParameters(message.Payload, header.Mode)
}

func validateSharedAccept(message sharedMessage, mode sharedMode, direction alsa.Stream) (sharedStreamParameters, error) {
	header := message.Header
	if header.Operation != sharedOperationAccept {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared handshake expected accept, got operation %d", header.Operation)
	}
	if header.Mode != mode || header.Direction != direction {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared accept mode or direction differs from hello")
	}
	if header.Generation == 0 || header.ClientID == 0 {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared accept requires generation and client id")
	}
	if header.Descriptors != 3 || len(message.Descriptors) != 3 {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared accept requires memory, data, and space descriptors")
	}
	if header.PayloadSize != sharedParametersSize || len(message.Payload) != sharedParametersSize {
		return sharedStreamParameters{}, fmt.Errorf("alsa pcm: shared accept must carry exactly %d parameter bytes", sharedParametersSize)
	}
	return unmarshalSharedStreamParameters(message.Payload, header.Mode)
}

func validateSharedTerminal(message sharedMessage, operation sharedOperation, generation, clientID uint64) error {
	header := message.Header
	if operation != sharedOperationReject && operation != sharedOperationDisconnect {
		return fmt.Errorf("alsa pcm: invalid shared terminal operation %d", operation)
	}
	if header.Operation != operation {
		return fmt.Errorf("alsa pcm: expected shared terminal operation %d, got %d", operation, header.Operation)
	}
	if header.Generation != generation || header.ClientID != clientID {
		return fmt.Errorf("alsa pcm: shared terminal identity mismatch")
	}
	if header.Descriptors != 0 || len(message.Descriptors) != 0 {
		return fmt.Errorf("alsa pcm: shared terminal message must not carry descriptors")
	}
	if header.PayloadSize != uint32(len(message.Payload)) {
		return fmt.Errorf("alsa pcm: shared terminal payload size mismatch")
	}
	return nil
}
