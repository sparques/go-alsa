//go:build linux

package pcm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode"

	"golang.org/x/sys/unix"
)

type sharedEndpointListener struct {
	mu        sync.Mutex
	socket    int
	directory int
	name      string
	path      string
	device    uint64
	inode     uint64
	closeOnce sync.Once
	closeErr  error
}

func sharedEndpointName(key string) (string, error) {
	if key == "" || len(key) > 64 || key == "." || key == ".." {
		return "", fmt.Errorf("alsa pcm: invalid shared endpoint key")
	}
	for _, character := range key {
		if !unicode.IsLetter(character) && !unicode.IsDigit(character) && !strings.ContainsRune("._-", character) {
			return "", fmt.Errorf("alsa pcm: invalid shared endpoint key %q", key)
		}
	}
	return "go-alsa-" + key + ".sock", nil
}

func openSharedRuntimeDirectory(path string) (int, error) {
	if !filepath.IsAbs(path) {
		return -1, fmt.Errorf("alsa pcm: shared runtime directory must be absolute")
	}
	descriptor, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return -1, fmt.Errorf("alsa pcm: open shared runtime directory: %w", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(descriptor, &stat); err != nil {
		unix.Close(descriptor)
		return -1, fmt.Errorf("alsa pcm: stat shared runtime directory: %w", err)
	}
	if stat.Uid != uint32(os.Geteuid()) || stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Mode&0o077 != 0 {
		unix.Close(descriptor)
		return -1, fmt.Errorf("alsa pcm: shared runtime directory must be owner-controlled with no group or other access")
	}
	return descriptor, nil
}

func listenSharedEndpoint(runtimeDirectory, key string) (listener *sharedEndpointListener, err error) {
	name, err := sharedEndpointName(key)
	if err != nil {
		return nil, err
	}
	directory, err := openSharedRuntimeDirectory(runtimeDirectory)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			unix.Close(directory)
		}
	}()
	path := filepath.Join(runtimeDirectory, name)
	if len(path) >= 108 {
		return nil, fmt.Errorf("alsa pcm: shared endpoint path is too long")
	}
	if err := removeStaleSharedEndpoint(directory, path, name); err != nil {
		return nil, err
	}
	socket, err := unix.Socket(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("alsa pcm: create shared endpoint socket: %w", err)
	}
	defer func() {
		if err != nil {
			unix.Close(socket)
		}
	}()
	if err := unix.Bind(socket, &unix.SockaddrUnix{Name: path}); err != nil {
		return nil, fmt.Errorf("alsa pcm: bind shared endpoint: %w", err)
	}
	if err := unix.Fchmodat(directory, name, 0o600, 0); err != nil {
		unix.Unlinkat(directory, name, 0)
		return nil, fmt.Errorf("alsa pcm: protect shared endpoint: %w", err)
	}
	if err := unix.Listen(socket, 128); err != nil {
		unix.Unlinkat(directory, name, 0)
		return nil, fmt.Errorf("alsa pcm: listen on shared endpoint: %w", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstatat(directory, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		unix.Unlinkat(directory, name, 0)
		return nil, fmt.Errorf("alsa pcm: stat bound shared endpoint: %w", err)
	}
	return &sharedEndpointListener{
		socket: socket, directory: directory, name: name, path: path,
		device: uint64(stat.Dev), inode: stat.Ino,
	}, nil
}

func removeStaleSharedEndpoint(directory int, path, name string) error {
	var stat unix.Stat_t
	err := unix.Fstatat(directory, name, &stat, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, syscall.ENOENT) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("alsa pcm: inspect shared endpoint: %w", err)
	}
	if stat.Uid != uint32(os.Geteuid()) || stat.Mode&unix.S_IFMT != unix.S_IFSOCK {
		return fmt.Errorf("alsa pcm: existing shared endpoint is not an owned socket")
	}
	probe, err := unix.Socket(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	err = unix.Connect(probe, &unix.SockaddrUnix{Name: path})
	unix.Close(probe)
	if err == nil {
		return fmt.Errorf("alsa pcm: shared endpoint is already active")
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("alsa pcm: probe existing shared endpoint: %w", err)
	}
	if err := unix.Unlinkat(directory, name, 0); err != nil {
		return fmt.Errorf("alsa pcm: remove stale shared endpoint: %w", err)
	}
	return nil
}

func (l *sharedEndpointListener) Close() error {
	if l == nil {
		return nil
	}
	l.closeOnce.Do(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		var errs []error
		if l.socket >= 0 {
			errs = append(errs, unix.Close(l.socket))
			l.socket = -1
		}
		if l.directory >= 0 {
			var stat unix.Stat_t
			if err := unix.Fstatat(l.directory, l.name, &stat, unix.AT_SYMLINK_NOFOLLOW); err == nil {
				if uint64(stat.Dev) == l.device && stat.Ino == l.inode {
					errs = append(errs, unix.Unlinkat(l.directory, l.name, 0))
				}
			} else if !errors.Is(err, syscall.ENOENT) {
				errs = append(errs, err)
			}
			errs = append(errs, unix.Close(l.directory))
			l.directory = -1
		}
		l.closeErr = errors.Join(errs...)
	})
	return l.closeErr
}
