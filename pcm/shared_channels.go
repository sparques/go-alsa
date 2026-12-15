package pcm

import (
	"fmt"
	"sync"
)

type sharedChannelClaims struct {
	mu     sync.Mutex
	owners []uint64
}

func newSharedChannelClaims(channels int) (*sharedChannelClaims, error) {
	if channels <= 0 || channels > maximumRouteChannels {
		return nil, fmt.Errorf("alsa pcm: shared channel count must be between 1 and %d", maximumRouteChannels)
	}
	return &sharedChannelClaims{owners: make([]uint64, channels)}, nil
}

func (c *sharedChannelClaims) claim(clientID uint64, first, count int) error {
	if c == nil || len(c.owners) == 0 {
		return fmt.Errorf("alsa pcm: uninitialized shared channel claims")
	}
	if clientID == 0 {
		return fmt.Errorf("alsa pcm: shared channel client id is zero")
	}
	if first < 0 || count <= 0 || first > len(c.owners)-count {
		return fmt.Errorf("alsa pcm: invalid shared channel range %d+%d of %d", first, count, len(c.owners))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for channel := first; channel < first+count; channel++ {
		if owner := c.owners[channel]; owner != 0 && owner != clientID {
			return fmt.Errorf("alsa pcm: shared channel %d is owned by client %d", channel, owner)
		}
	}
	for channel := first; channel < first+count; channel++ {
		c.owners[channel] = clientID
	}
	return nil
}

func (c *sharedChannelClaims) release(clientID uint64) int {
	if c == nil || clientID == 0 {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	released := 0
	for channel, owner := range c.owners {
		if owner == clientID {
			c.owners[channel] = 0
			released++
		}
	}
	return released
}

func (c *sharedChannelClaims) owner(channel int) (uint64, error) {
	if c == nil || channel < 0 || channel >= len(c.owners) {
		return 0, fmt.Errorf("alsa pcm: invalid shared channel %d", channel)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.owners[channel], nil
}
