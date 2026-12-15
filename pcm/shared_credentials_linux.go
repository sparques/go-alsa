//go:build linux

package pcm

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// sharedPeerCredentials is the kernel-authenticated identity of a connected
// Unix-domain peer. Configuration input can never supply these values.
type sharedPeerCredentials struct {
	PID int32
	UID uint32
	GID uint32
}

type sharedPeerPolicy func(sharedPeerCredentials) error

func authenticateSharedPeer(socket int, policy sharedPeerPolicy) (sharedPeerCredentials, error) {
	credentials, err := unix.GetsockoptUcred(socket, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return sharedPeerCredentials{}, fmt.Errorf("alsa pcm: read shared peer credentials: %w", err)
	}
	peer := sharedPeerCredentials{PID: credentials.Pid, UID: credentials.Uid, GID: credentials.Gid}
	if policy == nil {
		if peer.UID != uint32(os.Geteuid()) {
			return sharedPeerCredentials{}, fmt.Errorf("alsa pcm: shared peer uid %d does not match broker uid %d", peer.UID, os.Geteuid())
		}
		return peer, nil
	}
	if err := policy(peer); err != nil {
		return sharedPeerCredentials{}, fmt.Errorf("alsa pcm: shared peer rejected: %w", err)
	}
	return peer, nil
}
