//go:build linux

package pcm

import (
	"bytes"
	"errors"
	"syscall"
	"testing"

	alsa "github.com/sparques/go-alsa"
	"golang.org/x/sys/unix"
)

func sharedSocketPair(t *testing.T) [2]int {
	t.Helper()
	sockets, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		unix.Close(sockets[0])
		unix.Close(sockets[1])
	})
	return sockets
}

func TestSharedMessageTransport(t *testing.T) {
	sockets := sharedSocketPair(t)
	event, err := unix.Eventfd(0, unix.EFD_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(event)
	payload := []byte("parameters")
	header := sharedMessageHeader{
		Operation: sharedOperationAccept, Mode: sharedModeMix, Direction: alsa.Playback,
		PayloadSize: uint32(len(payload)), Generation: 3, ClientID: 4, Descriptors: 1,
	}
	if err := sendSharedMessage(sockets[0], header, payload, []int{event}); err != nil {
		t.Fatal(err)
	}
	message, err := receiveSharedMessage(sockets[1])
	if err != nil {
		t.Fatal(err)
	}
	defer closeSharedDescriptors(message.Descriptors)
	if message.Header != header || !bytes.Equal(message.Payload, payload) || len(message.Descriptors) != 1 {
		t.Fatalf("message = %#v", message)
	}
	flags, err := unix.FcntlInt(uintptr(message.Descriptors[0]), unix.F_GETFD, 0)
	if err != nil {
		t.Fatal(err)
	}
	if flags&unix.FD_CLOEXEC == 0 {
		t.Fatal("received descriptor lacks close-on-exec")
	}
}

func TestSharedMessageTransportRejectsCountMismatch(t *testing.T) {
	sockets := sharedSocketPair(t)
	header := sharedMessageHeader{
		Operation: sharedOperationAccept, Mode: sharedModeMix, Direction: alsa.Playback,
		Generation: 1, ClientID: 1, Descriptors: 1,
	}
	packet := make([]byte, sharedProtocolHeaderSize)
	if err := header.marshal(packet); err != nil {
		t.Fatal(err)
	}
	if _, err := unix.SendmsgN(sockets[0], packet, nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := receiveSharedMessage(sockets[1]); err == nil {
		t.Fatal("missing descriptor accepted")
	}
}

func TestSharedMessageTransportRejectsTruncation(t *testing.T) {
	sockets := sharedSocketPair(t)
	header := sharedMessageHeader{Operation: sharedOperationHello, Mode: sharedModeMix, Direction: alsa.Playback}
	packet := make([]byte, sharedProtocolHeaderSize+sharedMaximumPayload+1)
	if err := header.marshal(packet); err != nil {
		t.Fatal(err)
	}
	if _, err := unix.SendmsgN(sockets[0], packet, nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := receiveSharedMessage(sockets[1]); err == nil {
		t.Fatal("truncated packet accepted")
	}
}

func TestSharedMessageSendValidation(t *testing.T) {
	header := sharedMessageHeader{Operation: sharedOperationHello, Mode: sharedModeMix, Direction: alsa.Playback}
	if err := sendSharedMessage(-1, header, []byte{1}, nil); err == nil {
		t.Fatal("mismatched payload accepted")
	}
	header.PayloadSize = 1
	header.Descriptors = 1
	if err := sendSharedMessage(-1, header, []byte{1}, nil); err == nil {
		t.Fatal("mismatched descriptor count accepted")
	}
}

func TestCloseSharedDescriptors(t *testing.T) {
	event, err := unix.Eventfd(0, unix.EFD_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	closeSharedDescriptors([]int{event})
	var stat unix.Stat_t
	if err := unix.Fstat(event, &stat); !errors.Is(err, syscall.EBADF) {
		t.Fatalf("fstat closed descriptor = %v; want EBADF", err)
	}
}
