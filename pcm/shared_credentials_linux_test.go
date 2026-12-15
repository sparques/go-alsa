//go:build linux

package pcm

import (
	"errors"
	"os"
	"testing"
)

func TestAuthenticateSharedPeerDefaultPolicy(t *testing.T) {
	sockets := sharedSocketPair(t)
	peer, err := authenticateSharedPeer(sockets[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	if peer.PID != int32(os.Getpid()) || peer.UID != uint32(os.Geteuid()) || peer.GID != uint32(os.Getegid()) {
		t.Fatalf("peer = %#v; process = pid %d uid %d gid %d", peer, os.Getpid(), os.Geteuid(), os.Getegid())
	}
}

func TestAuthenticateSharedPeerCustomPolicy(t *testing.T) {
	sockets := sharedSocketPair(t)
	want := errors.New("denied")
	called := false
	_, err := authenticateSharedPeer(sockets[0], func(peer sharedPeerCredentials) error {
		called = true
		if peer.UID != uint32(os.Geteuid()) {
			t.Fatalf("peer uid = %d; want %d", peer.UID, os.Geteuid())
		}
		return want
	})
	if !called || !errors.Is(err, want) {
		t.Fatalf("authenticate error = %v; want wrapped denial", err)
	}
}

func TestAuthenticateSharedPeerInvalidSocket(t *testing.T) {
	if _, err := authenticateSharedPeer(-1, nil); err == nil {
		t.Fatal("invalid socket authenticated")
	}
}
