package pcm

import "fmt"

// mixInterleavedQ31 sums equally sized signed Q1.31 client buffers and
// saturates once per output sample. It performs no allocation. An empty source
// set writes silence.
func mixInterleavedQ31(destination []int32, sources [][]int32) error {
	for index, source := range sources {
		if len(source) != len(destination) {
			return fmt.Errorf("alsa pcm: shared mix source %d has %d samples, need %d", index, len(source), len(destination))
		}
	}
	for sample := range destination {
		var accumulator int64
		for _, source := range sources {
			accumulator += int64(source[sample])
		}
		destination[sample] = saturateQ31(accumulator)
	}
	return nil
}
