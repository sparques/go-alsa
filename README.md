# go-alsa

`go-alsa` is an in-progress, Go-native implementation of Linux ALSA userspace
support. Production packages do not use cgo or dynamically load libasound.

The first implementation milestone covers direct kernel ALSA devices. See
[`plan.md`](plan.md) for the compatibility roadmap. APIs are unstable before
v1.0.

## Current status

The package can enumerate ALSA cards and playback/capture PCM devices on Linux
amd64 and arm64. It also provides direct-hardware PCM streaming, typed raw
control access, control events and TLVs, an initial simple-mixer layer, ALSA
configuration evaluation, and software `plug` conversion. Shared and external-
server plugins remain explicit compatibility boundaries.

```go
cards, err := alsa.Cards()
if err != nil {
    log.Fatal(err)
}
for _, card := range cards {
    fmt.Printf("%d: %s (%s)\n", card.Number, card.Name, card.ID)
}
```

Linux amd64 and arm64 are the initial release-blocking architectures.
See [compatibility](docs/compatibility.md), [troubleshooting](docs/troubleshooting.md),
and the current [hardware/build test matrix](docs/test-matrix.md) for precise
support boundaries and reproducible evidence.

Run `go run ./cmd/alsa-info-go` to inspect the cards and PCM devices reported by
the kernel.

`alsa-pcm-go` is a headerless raw-PCM capture/playback smoke tool built entirely
on the public Go API. For example, capture five seconds of mono 48 kHz S16_LE:

```sh
go run ./cmd/alsa-pcm-go -device hw:3,0 -capture -channels 1 -duration 5s > capture.raw
```

Play a stereo raw stream through a device with exact parameters:

```sh
go run ./cmd/alsa-pcm-go -device hw:3,0 -channels 2 -exact < playback.raw
```

The direction-specific `go-arecord` and `go-aplay` commands provide the same
raw streaming engine with conventional command names.

Inspect simple mixer and enumerated controls without libasound:

```sh
go run ./cmd/go-amixer -card Device
go run ./cmd/go-amixer -card Device -name Mic -capture-volume 0.5
```

Direct hardware names can be parsed and resolved without libasound:

```go
device, err := alsa.ResolveHardwarePCM("hw:CARD=Generic,DEV=0", alsa.Capture)
if err != nil {
    log.Fatal(err)
}
fmt.Println(device.PCM.Path)
```

Parsed configuration can also open named definitions that evaluate directly to
`type hw`; other plugin types remain explicit until their graph implementation
is available:

```go
document, err := config.Parse("application.conf", `pcm.radio { type hw card Device device 0 }`)
if err != nil {
    log.Fatal(err)
}
handle, err := pcm.OpenNamed(config.NewEvaluator(document, config.EvalOptions{}), "radio", alsa.Capture)
```

## Playing a 1 kHz sine wave through `default`

This example loads the conventional system configuration explicitly, resolves
the named `default` playback graph, and plays two seconds of a 1 kHz tone. The
configuration loader is deliberately hermetic, so the ALSA configuration root
and main file are supplied rather than discovered implicitly.

```go
package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"math"
	"time"

	alsa "github.com/sparques/go-alsa"
	"github.com/sparques/go-alsa/config"
	"github.com/sparques/go-alsa/pcm"
)

const (
	rate         = 48000
	channels     = 2
	periodFrames = 480
	bufferFrames = 4800
)

func main() {
	cards, err := alsa.Cards()
	if err != nil {
		log.Fatal(err)
	}
	evalOptions, err := alsa.ConfigEvalOptions(cards)
	if err != nil {
		log.Fatal(err)
	}
	tree, err := config.LoadTree(config.TreeOptions{
		Root: "/usr/share/alsa", Main: "alsa.conf", Eval: evalOptions,
	})
	if err != nil {
		log.Fatal(err)
	}
	evaluator := config.NewEvaluator(tree.Document, evalOptions)
	plan, err := pcm.PlanNamed(evaluator, "default", alsa.Playback)
	if err != nil {
		if errors.Is(err, pcm.ErrUnsupportedPlugin) {
			log.Fatalf("system default ends in an unsupported plugin: %v", err)
		}
		log.Fatal(err)
	}

	handle, err := pcm.OpenHardware(plan.HardwareSelector, alsa.Playback)
	if err != nil {
		log.Fatal(err)
	}
	defer handle.Close()

	application := pcm.ConversionParams{Format: pcm.S16LE, Channels: channels, Rate: rate}
	setup, converter, err := plan.ConfigureHandle(handle, pcm.PlugHardwareRequest{
		Application: application, PeriodFrames: periodFrames, BufferFrames: bufferFrames,
	}, nil)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := handle.ConfigureSoftwareDefaults(); err != nil {
		log.Fatal(err)
	}
	if err := handle.Prepare(); err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for first := 0; first < 2*rate; first += periodFrames {
		frames := min(periodFrames, 2*rate-first)
		applicationBytes := make([]byte, frames*channels*2)
		for frame := 0; frame < frames; frame++ {
			sample := int16(math.Round(0.25 * 32767 * math.Sin(2*math.Pi*1000*float64(first+frame)/rate)))
			for channel := 0; channel < channels; channel++ {
				binary.LittleEndian.PutUint16(applicationBytes[(frame*channels+channel)*2:], uint16(sample))
			}
		}
		if converter == nil {
			if err := writeAll(ctx, handle, applicationBytes, channels*2); err != nil {
				log.Fatal(err)
			}
			continue
		}
		hardwareFrames, err := converter.PendingFrames(frames)
		if err != nil {
			log.Fatal(err)
		}
		hardwareWidth, _ := setup.Format.PhysicalBytes()
		converted := make([]byte, hardwareFrames*setup.Channels*hardwareWidth)
		scratchSamples, err := converter.ScratchSamples(frames)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := converter.WriteInterleavedBytes(ctx, handle, converted, applicationBytes, make([]int32, scratchSamples)); err != nil {
			log.Fatal(err)
		}
	}
	if converter != nil {
		tailFrames, err := converter.PendingFlushFrames()
		if err != nil {
			log.Fatal(err)
		}
		hardwareWidth, _ := setup.Format.PhysicalBytes()
		if _, err := converter.FlushPlayback(ctx, handle,
			make([]byte, tailFrames*setup.Channels*hardwareWidth),
			make([]int32, tailFrames*setup.Channels)); err != nil {
			log.Fatal(err)
		}
	}
	if err := handle.Drain(ctx); err != nil {
		log.Fatal(err)
	}
}

func writeAll(ctx context.Context, handle *pcm.Handle, buffer []byte, frameBytes int) error {
	for len(buffer) != 0 {
		frames, err := handle.WriteInterleavedBytes(ctx, buffer)
		if err != nil {
			return err
		}
		if frames == 0 {
			return fmt.Errorf("ALSA playback made no progress")
		}
		buffer = buffer[frames*frameBytes:]
	}
	return nil
}
```

The example works when `default` resolves to the currently implemented routing
nodes and a `plug`/`hw` endpoint. Many desktop configurations instead end in
`dmix`, PipeWire, PulseAudio, or another server plugin. Those return a typed
`pcm.ErrUnsupportedPlugin`; go-alsa does not silently bypass the configured
audio server and open hardware directly.

Conventional kernel mixer controls are grouped by their Playback/Capture
Switch/Volume suffixes. Raw values and decoded hundredths-of-a-decibel values
are both available:

```go
handle, err := mixer.Open("3")
if err != nil {
    log.Fatal(err)
}
defer handle.Close()

elements, err := handle.Elements()
if err != nil {
    log.Fatal(err)
}
for _, element := range elements {
    if element.HasPlaybackVolume() {
        volume, err := element.PlaybackVolume()
        if err != nil {
            log.Fatal(err)
        }
        fmt.Printf("%s: raw=%v dB=%v\n", element.Name, volume.Values, volume.DB)
    }
}
```

Hardware tests are opt-in. For a direct PCM with its output cabled to its input,
run the analog loopback test with:

```sh
GO_ALSA_TEST_LOOPBACK_PCM=hw:3,0 go test ./pcm -run TestHardwareLoopback -v
```

The current test supports asymmetric stereo-playback/mono-capture USB adapters,
transfers one second at 48 kHz, checks spectral dominance of the looped-back
1 kHz tone, and requires zero reported XRUNs.
