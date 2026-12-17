//go:build linux

package pcm

import (
	"os"
	"path/filepath"
	"testing"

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
