//go:build linux

package pcm

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func secureRuntimeDirectory(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	return directory
}

func TestSharedEndpointAcceptAndConnect(t *testing.T) {
	directory := secureRuntimeDirectory(t)
	listener, err := listenSharedEndpoint(directory, "accept")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct {
		socket int
		err    error
	}, 1)
	go func() {
		socket, err := listener.Accept(t.Context())
		done <- struct {
			socket int
			err    error
		}{socket, err}
	}()
	client, err := connectSharedEndpoint(directory, "accept")
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(client)
	accepted := <-done
	if accepted.err != nil {
		t.Fatal(accepted.err)
	}
	defer unix.Close(accepted.socket)
}

func TestSharedEndpointAcceptCancellationAndClose(t *testing.T) {
	directory := secureRuntimeDirectory(t)
	listener, err := listenSharedEndpoint(directory, "cancel")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	canceled := make(chan error, 1)
	go func() {
		_, err := listener.Accept(ctx)
		canceled <- err
	}()
	cancel()
	select {
	case err := <-canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled accept = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled accept did not return")
	}
	closed := make(chan error, 1)
	go func() {
		_, err := listener.Accept(context.Background())
		closed <- err
	}()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-closed:
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("closed accept = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("listener close did not wake accept")
	}
}

func TestSharedEndpointLifecycle(t *testing.T) {
	directory := secureRuntimeDirectory(t)
	listener, err := listenSharedEndpoint(directory, "radio.playback")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(listener.path); err != nil {
		t.Fatal(err)
	}
	if second, err := listenSharedEndpoint(directory, "radio.playback"); err == nil || second != nil {
		t.Fatalf("second listener = %#v, %v", second, err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := os.Lstat(listener.path); !os.IsNotExist(err) {
		t.Fatalf("endpoint remains after close: %v", err)
	}
}

func TestSharedEndpointReclaimsOwnedStaleSocket(t *testing.T) {
	directory := secureRuntimeDirectory(t)
	path := filepath.Join(directory, "go-alsa-stale.sock")
	socket, err := unix.Socket(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Bind(socket, &unix.SockaddrUnix{Name: path}); err != nil {
		t.Fatal(err)
	}
	unix.Close(socket)
	listener, err := listenSharedEndpoint(directory, "stale")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
}

func TestSharedEndpointRejectsUnsafePaths(t *testing.T) {
	directory := secureRuntimeDirectory(t)
	for _, key := range []string{"", ".", "../escape", "with/slash"} {
		if listener, err := listenSharedEndpoint(directory, key); err == nil || listener != nil {
			t.Errorf("unsafe key %q = %#v, %v", key, listener, err)
		}
	}
	if err := os.Chmod(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if listener, err := listenSharedEndpoint(directory, "unsafe-mode"); err == nil || listener != nil {
		t.Fatalf("unsafe directory = %#v, %v", listener, err)
	}
}

func TestSharedEndpointCloseDoesNotRemoveReplacement(t *testing.T) {
	directory := secureRuntimeDirectory(t)
	listener, err := listenSharedEndpoint(directory, "replacement")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(listener.path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listener.path, []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(listener.path); err != nil || string(contents) != "replacement" {
		t.Fatalf("replacement = %q, %v", contents, err)
	}
}
