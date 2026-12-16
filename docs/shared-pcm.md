# Shared PCM compatibility and design

## Compatibility boundary

The first shared-device implementation will be a go-alsa-native broker. It is
not presented as ALSA `dmix`, `dsnoop`, or `dshare`, and configuration nodes
with those types continue to return `pcm.ErrUnsupportedPlugin`.

The package-native configuration names are reserved as `go_dmix`,
`go_dsnoop`, and `go_dshare`. They describe the familiar operations but make
no System V IPC or libasound interoperability claim. Supporting the standard
names requires a separately reviewed compatibility implementation and tests
that run native Go and libasound clients against the same IPC objects.

This boundary avoids silently creating a second, incompatible shared-memory
universe under an established ALSA name. Applications can still choose direct
hardware, the existing software `plug` stage, or an explicitly configured
go-alsa broker.

## Initial broker scope

One broker process owns and clocks each direct hardware PCM. Clients connect
through a Unix `SOCK_SEQPACKET` control socket and exchange audio through
sealed shared-memory rings. The broker supports:

- `go_dmix`: multiple playback clients mixed into one hardware stream;
- `go_dsnoop`: one hardware capture stream fanned out to independent readers;
- `go_dshare`: disjoint hardware channels assigned to clients without mixing.

The initial implementation targets clients using this Go module on one host.
It does not accept arbitrary file descriptors or configuration-directed code.
Hardware parameters are fixed for the lifetime of a broker generation;
application parameters may be adapted by the existing plug converter outside
the shared engine.

## Endpoint identity and permissions

A broker endpoint is identified by the canonical direct hardware selector,
stream direction, and an explicit broker key. Socket paths live below a
caller-selected runtime directory. The library never guesses a world-writable
directory and never uses an unsanitized configuration string as a path.

The listener and shared-memory objects default to owner-only access. The
broker verifies Unix peer credentials and applies an explicit same-UID policy
unless the caller supplies a stricter allow function. Group sharing must be
opted into together with an exact file mode and credential policy. Existing
paths are opened without following symlinks and their type and owner are
checked before use.

## Control protocol

Every message has a fixed header containing a magic value, protocol version,
operation, payload length, broker generation, and client ID. Integer fields
use little endian. Payload lengths, channel counts, frame counts, and file
descriptor counts are bounded before allocation or mapping.

Connection setup negotiates:

1. protocol version and operation (`mix`, `snoop`, or `share`);
2. stream direction and application-visible parameters;
3. the broker's fixed hardware parameters and ring geometry;
4. client channel ownership for `go_dshare`;
5. shared-memory and event descriptors transferred with `SCM_RIGHTS`.

Unknown versions or operations fail closed. Configuration files cannot choose
socket protocol fields directly.

## Shared rings and memory ordering

Each client has a single-producer/single-consumer ring. Positions are monotonic
64-bit frame counters; byte offsets are derived modulo the power-of-two ring
capacity. Producer data writes happen before a release store of the write
position. Consumers acquire the write position before reading samples, then
release the read position. The inverse ordering applies when producers reclaim
space. Positions never share a cache line with sample storage or unrelated
client counters.

The wire sample domain is signed Q1.31 interleaved PCM. Conversion to and from
device formats uses the existing integer codecs. `go_dmix` sums each frame in
a signed 64-bit accumulator and saturates once to Q1.31. It does not wrap and
does not apply an undocumented gain. Clients that need headroom provide gain
in their route matrix. `go_dshare` rejects overlapping channel claims.

Rings contain no process-local pointers. Their header includes magic, version,
generation, direction, channels, capacity, and mapped byte length. Every value
is validated before either side indexes sample memory.

## Clocking, latency, and slow clients

The hardware stream is the sole clock. The broker services complete periods
and publishes a monotonic hardware-frame timeline plus matching kernel
timestamp snapshots.

For playback, an empty client ring contributes silence. A client that remains
full is not allowed to block other clients; its writes wait or fail according
to its context. For capture, each reader has an independent ring. The producer
never overwrites unread slots concurrently owned by that ring's consumer. A
full ring drops new frames for only that client, increments its overrun count,
and reports a typed discontinuity before returning subsequent data. A future
resynchronization policy may replace a ring under broker control, but cannot
move the consumer-owned position while the client is reading it.

Broker latency is the hardware delay plus queued broker frames and any plug
converter latency. No goroutine is created per audio frame or conversion
stage. Steady-state service performs no allocation.

## Lifecycle and recovery

The broker holds an advisory endpoint lock for its generation. Clients retain
pidfds where available; otherwise the control socket is the liveness signal.
Disconnect removes the client's ring and channel claims. Shared-memory file
descriptors are anonymous and disappear after the final close.

Hardware XRUN and suspend recovery reuse the direct PCM recovery policy. A
recovery increments the generation discontinuity counter and wakes every
client. Hot unplug terminates the generation with `alsa.ErrDisconnected`.
Clients never continue against a newly opened device without renegotiating.

After a broker crash, the kernel closes its hardware descriptor and anonymous
shared memory is reclaimed. The next owner may take the endpoint lock and
create a new generation. A stale socket is removed only after type, ownership,
lock, and failed-connect checks establish that no live broker owns it.

## Test and compatibility gates

Before the package-native nodes are enabled in named graphs, tests must cover:

- exact mixing, saturation, silence, channel isolation, and wraparound;
- concurrent producers/readers under the race detector;
- short rings, slow and crashed clients, broker crash/restart, and stale paths;
- credential and filesystem attacks, malformed control messages, and mapping
  bounds;
- XRUN, suspend, hotplug, context cancellation, and timestamp continuity;
- `snd-aloop` signal integrity with many simultaneous clients;
- long-duration clock and resource-leak stress.

Standard ALSA plugin names remain unsupported until differential tests also
cover libasound-created System V objects, semaphore behavior, permissions,
pointer arithmetic, cleanup, and mixed Go/libasound client stress.
