package pcm

import "fmt"

type sharedFrameReader interface {
	ringChannels() int
	readFrames([]int32) (int, error)
}

type sharedFrameWriter interface {
	ringChannels() int
	writeFrames([]int32) (int, error)
}

// serviceSharedMixPeriod consumes up to one destination-sized period from
// each client ring, substitutes silence for unavailable frames, and mixes the
// client periods into destination. Scratch contains one destination-sized
// slice per client and consumed receives each client's frame count. All shape
// validation happens before ring positions change. The function allocates no
// memory and is intended for one broker service goroutine.
func serviceSharedMixPeriod[R sharedFrameReader](destination []int32, channels int, clients []R, scratch [][]int32, consumed []int) error {
	if channels <= 0 || channels > maximumRouteChannels {
		return fmt.Errorf("alsa pcm: shared service channels must be between 1 and %d", maximumRouteChannels)
	}
	if len(destination)%channels != 0 {
		return fmt.Errorf("alsa pcm: shared service destination contains a partial frame")
	}
	if len(scratch) != len(clients) || len(consumed) != len(clients) {
		return fmt.Errorf("alsa pcm: shared service client metadata has inconsistent lengths")
	}
	for index, client := range clients {
		if client.ringChannels() != channels {
			return fmt.Errorf("alsa pcm: shared service client %d has incompatible channels", index)
		}
		if len(scratch[index]) != len(destination) {
			return fmt.Errorf("alsa pcm: shared service scratch %d holds %d samples, need exactly %d", index, len(scratch[index]), len(destination))
		}
	}

	sources := scratch[:len(clients)]
	for index, client := range clients {
		period := sources[index]
		clear(period)
		frames, err := client.readFrames(period)
		if err != nil {
			return fmt.Errorf("alsa pcm: read shared mix client %d: %w", index, err)
		}
		consumed[index] = frames
	}
	return mixInterleavedQ31(destination, sources)
}

// serviceSharedCapturePeriod offers one captured hardware period to every
// client independently. A full client drops new frames rather than blocking
// other readers or allowing the producer to overwrite storage concurrently
// owned by its consumer. Written and dropped receive per-client frame counts.
// All shape validation happens before any ring position changes. The function
// allocates no memory and is intended for one broker service goroutine.
func serviceSharedCapturePeriod[W sharedFrameWriter](source []int32, channels int, clients []W, written, dropped []int) error {
	if channels <= 0 || channels > maximumRouteChannels {
		return fmt.Errorf("alsa pcm: shared service channels must be between 1 and %d", maximumRouteChannels)
	}
	if len(source)%channels != 0 {
		return fmt.Errorf("alsa pcm: shared capture source contains a partial frame")
	}
	if len(written) != len(clients) || len(dropped) != len(clients) {
		return fmt.Errorf("alsa pcm: shared capture client metadata has inconsistent lengths")
	}
	for index, client := range clients {
		if client.ringChannels() != channels {
			return fmt.Errorf("alsa pcm: shared capture client %d has incompatible channels", index)
		}
	}

	periodFrames := len(source) / channels
	for index, client := range clients {
		frames, err := client.writeFrames(source)
		if err != nil {
			return fmt.Errorf("alsa pcm: write shared capture client %d: %w", index, err)
		}
		written[index] = frames
		dropped[index] = periodFrames - frames
	}
	return nil
}
