# Architecture

This repository should be implemented as two Go deliverables:

- `videolib`: a deterministic compiler from `video-spec` YAML to an executable FFmpeg render plan.
- `videocli`: a thin command-line wrapper around `videolib`.

The important design choice is to treat `video-spec` as data that is parsed,
validated, normalized, and compiled. Avoid modeling it as a set of imperative
FFmpeg snippets. FFmpeg command generation should be the last step, after the
spec has been converted into a validated internal render plan.

## Goals

- Deterministic output: identical spec, defaults, asset metadata, and options
  produce identical FFmpeg arguments.
- Strong diagnostics: parse, schema, reference, timeline, and FFmpeg planning
  errors should include a field path and, where possible, YAML line and column.
- Library-first design: every useful operation is available from `videolib`;
  `videocli` only handles files, flags, process execution, and terminal output.
- Shell-safe commands: the library returns `[]string` arguments, not a command
  string that must be evaluated by a shell.
- No media C bindings in v1: use the `ffmpeg` and `ffprobe` binaries through
  `os/exec` rather than linking against libav.

## Layout

Use the repository root as `package videolib`. A Go package name does not need
to match the module path, so the module can remain named after `video-spec`
while consumers import it with package name `videolib`.

```text
.
+-- go.mod
+-- spec/
|   +-- video-spec.v1.md
|   +-- video-spec.v1.schema.yaml
+-- types.go                 # public Spec, Asset, Scene, Effect, Output types
+-- decode.go                # YAML loading and source position collection
+-- validate.go              # schema and semantic validation entry points
+-- compile.go               # public Compile API
+-- command.go               # Command, Plan, Runner abstractions
+-- diagnostics.go           # structured errors and warnings
+-- internal/
|   +-- schema/              # embedded schema compilation and YAML-to-JSON
|   +-- normalize/           # defaulting and timeline expansion
|   +-- media/               # ffprobe adapter and media metadata model
|   +-- ffmpeg/              # filtergraph and argv compiler
|   +-- shellquote/          # small shell display helper, if needed
|   +-- cli/                 # Cobra command construction
+-- cmd/
    +-- videocli/
        +-- main.go
```

Keeping `videolib` at the root lets it embed `spec/video-spec.v1.schema.yaml`
directly with `embed`. `cmd/videocli` should import only the public `videolib`
API. If the CLI needs functionality not exposed by `videolib`, that usually
means the library API is incomplete.

## Library Choices

Use a small dependency set:

- YAML: `go.yaml.in/yaml/v3`. Use `yaml.Node` while decoding so diagnostics can
  retain line and column information. This is the maintained YAML v3 import path.
- JSON Schema: `github.com/santhosh-tekuri/jsonschema/v6`. The schema declares
  draft 2020-12, and this library exposes an explicit `Draft2020` setting.
- CLI: `github.com/spf13/cobra`. `videocli` will likely grow beyond one or two
  flags, and Cobra gives subcommands, help, completions, and flag validation.
- Testing diffs: `github.com/google/go-cmp/cmp` for golden render-plan and argv
  comparisons.
- Standard library: use `context`, `errors`, `fmt`, `io`, `os/exec`, `embed`,
  `encoding/json`, `time`, `log/slog`, and `testing`.

Do not use an FFmpeg wrapper library for v1. The hard part is the filtergraph,
and wrapper libraries tend to obscure labels, escaping, stream maps, and exact
argument order. Build a small typed FFmpeg argument and filtergraph compiler
inside `internal/ffmpeg` instead.

Do not add Viper initially. `videocli` should be controlled by explicit flags
and environment variables only where they are truly needed, such as overriding
`FFMPEG` or `FFPROBE` paths.

## Public API Shape

The library should expose a narrow API that supports parsing, validating,
compiling, printing, and optionally running FFmpeg.

```go
type DecodeOptions struct {
    Filename string
}

type CompileOptions struct {
    Timeline   string
    OutputPath string
    Probe      ProbeProvider
    Defaults   Defaults
}

type Command struct {
    Path string
    Args []string
}

type Plan struct {
    Command Command
    Inputs  []Input
    Outputs []OutputStream
}

type ProbeProvider interface {
    Probe(ctx context.Context, path string) (MediaInfo, error)
}

func Decode(r io.Reader, opts DecodeOptions) (*Spec, Diagnostics, error)
func Validate(ctx context.Context, spec *Spec, opts ValidateOptions) Diagnostics
func Compile(ctx context.Context, spec *Spec, opts CompileOptions) (*Plan, Diagnostics, error)
func Run(ctx context.Context, cmd Command, opts RunOptions) error
```

The exact names can change during implementation, but the separation should not:
decode does not probe files, validation does not generate FFmpeg, and command
execution is optional.

## Data Pipeline

`videolib` should process a spec in these stages:

1. Decode YAML into `yaml.Node`.
2. Convert the node tree to JSON-compatible values for schema validation.
3. Decode into Go structs using discriminated types for scenes and effects.
4. Apply renderer defaults explicitly. JSON Schema `default` values are
   annotations, so the validator should not be expected to mutate the spec.
5. Run semantic validation:
   - unique asset, scene, transition, and audio track labels
   - all references resolve
   - referenced media types are compatible with their uses
   - source times are ordered
   - scene and transition durations are positive
   - transition duration fits adjacent scene durations
   - output dimensions, frame rate, codecs, and sample rate are usable
6. Resolve the target timeline. If `timeline` is omitted, use scenes in listed
   order. If present, default to `main` unless the caller selects another named
   timeline.
7. Probe media only when needed to determine duration, stream presence, or
   compatibility that cannot be known from the spec.
8. Normalize into a render plan with concrete scene durations, absolute timeline
   positions, input usages, overlays, audio layers, and transitions.
9. Compile the render plan to FFmpeg inputs, `filter_complex`, maps, codec
   options, and output target.

## Time Model

Use `time.Duration` internally for durations. The spec's compact duration
syntax (`500ms`, `0.5s`, `1m5s`) matches Go duration syntax, so `time.ParseDuration`
can parse it.

Timecodes (`HH:MM:SS.mmm`) need a custom parser because they are source
positions, not wall-clock times. Convert them to `time.Duration` and preserve
the original source string for diagnostics if parsing fails.

Represent unknown durations explicitly:

```go
type DurationValue struct {
    Value time.Duration
    Known bool
}
```

Unknown durations should be resolved by `ffprobe` before FFmpeg compilation if
the filtergraph requires a duration, such as for crossfade offsets.

## FFmpeg Strategy

FFmpeg generation should target one deterministic command:

```text
ffmpeg -hide_banner -y [inputs...] -filter_complex "..." -map "[vout]" -map "[aout]" [codec/output args...] output.mp4
```

Represent arguments as structured values until the final `[]string`. Keep filter
labels generated by a monotonic allocator, for example `v0`, `a0`, `scene0v`,
`mainv`, and `mixa`.

### Inputs

For v1, allocate inputs by use rather than only by unique asset path. Reopening
the same asset for two different scene trims is simpler and more deterministic
than sharing one input and splitting it. This can be optimized later.

- Video scene: create one input for the asset.
- Image scene: create one looped image input or generate frames with a source
  filter when appropriate.
- Color scene: use FFmpeg's `color` source filter.
- Overlay effect: create an input for the overlay asset.
- Audio track: create an input for the track asset.

Use filter-level `trim` and `atrim` for frame-accurate source ranges. Optional
input pre-seeking can be added later as a performance optimization, but it
should not change the exact output.

### Scene Normalization

Normalize every scene to the selected output settings before stitching:

- video: width, height, sample aspect ratio, pixel format, frame rate, and PTS
- audio: sample rate, channel layout, format, and PTS

This is necessary because FFmpeg's `xfade` requires matching video parameters,
and `concat` requires segment streams to start at timestamp zero and have
compatible parameters.

Recommended renderer defaults:

- `format`: `mp4`
- `width`: `1920`
- `height`: `1080`
- `frameRate`: `30`
- `backgroundColor`: `black`
- `sampleRate`: `48000`
- `videoCodec`: `libx264` for `mp4`, `mov`, and `mkv`; `libvpx-vp9` for `webm`
- `audioCodec`: `aac` for `mp4`, `mov`, and `mkv`; `libopus` for `webm`

Document these defaults in the CLI help and keep them stable for a major
version.

### Effects

Compile effects in a stable order:

1. source trim and speed
2. base normalization
3. scene-local fades and volume changes
4. overlays and text, sorted by `layer` and then source order
5. timeline stitching
6. global audio track mixing
7. output normalization

Effect mapping:

- `fadein` and `fadeout`: video `fade`; audio `afade` when `applyToAudio` is true.
- `crossfadein` and `crossfadeout`: semantic hints on adjacent scenes. The
  timeline transition object should drive the actual `xfade` or `acrossfade`.
- `xfade`: FFmpeg `xfade`, with offset equal to previous accumulated visible
  duration minus transition duration.
- audio xfade: FFmpeg `acrossfade` when `applyToAudio` is true.
- `overlay`: FFmpeg `overlay` after scaling and opacity handling.
- `text`: FFmpeg `drawtext`. Escape text and font values through a dedicated
  FFmpeg filter escaping helper, not shell escaping.
- `volume`: FFmpeg `volume`; for timed linear changes, use an expression or
  split into supported fade/volume filters.

### Audio

Every visual scene should produce an audio stream. If the source has no usable
audio or the scene is image/color, generate silence with `anullsrc` for the
scene duration. That keeps concatenation and transitions predictable.

After the main scene audio is stitched, compile `audioTracks` as independent
layers:

- trim source audio with `atrim`
- reset timestamps with `asetpts=PTS-STARTPTS`
- apply volume and effects
- delay by `start`
- mix with main audio using `amix`

## Diagnostics

Use a `Diagnostic` type instead of returning plain strings from validation:

```go
type Diagnostic struct {
    Severity Severity
    Path     string // JSON pointer-like path, for example /scenes/0/effects/1
    Line     int
    Column   int
    Message  string
}
```

Schema validation errors, semantic validation errors, probe failures, and
compile failures should all be converted into diagnostics. `error` should be
reserved for API misuse, I/O failures, process failures, or "cannot continue"
conditions.

## CLI Shape

`videocli` should be a wrapper around the public API:

```text
videocli validate [file]
videocli compile  [file] --timeline main --format shell|json
videocli render   [file] -o out.mp4
videocli play     [file]
```

Use `-` or omitted file to read from stdin. `render` should execute FFmpeg
directly. `compile` should print either JSON argv or a display-only shell line.

The README's pipe-oriented examples should be interpreted carefully: piping a
generated command into `ffmpeg` is not a reliable process interface. Prefer:

```sh
cat sample.vspec | videocli render -o out.mp4
cat sample.vspec | videocli play
cat sample.vspec | videocli compile --format shell
```

If stdout rendering is desired, make it explicit:

```sh
cat sample.vspec | videocli render --stdout --container matroska | ffplay -
```

## Testing Strategy

Use layered tests:

- Parser tests for YAML decoding, defaults, and source locations.
- Time parser tests for compact durations and timecodes.
- Schema validation tests using invalid and valid fixtures.
- Semantic validation tests for duplicate labels, broken references, bad media
  types, impossible transitions, and unsupported timelines.
- Golden tests for normalized plans and FFmpeg argv/filtergraphs.
- CLI tests that run commands with fake `videolib` or fake FFmpeg paths.
- Integration tests gated behind an environment variable such as
  `VIDEOSPEC_FFMPEG_TESTS=1`; generate tiny local assets and verify FFmpeg can
  produce an output file.

Keep most tests independent of installed FFmpeg. The planner and filtergraph
compiler should be testable with a fake `ProbeProvider`.

## Implementation Order

1. Initialize Go module and root `videolib` package.
2. Add public spec types, duration parsing, and YAML decoding.
3. Embed and run schema validation.
4. Implement semantic validation and diagnostics.
5. Add a fake-probeable normalization layer.
6. Compile pass-through, trim, and simple concat to FFmpeg argv.
7. Add image and color scenes with silence generation.
8. Add fade, overlay, text, and volume effects.
9. Add timeline transitions, `xfade`, and `acrossfade`.
10. Add `audioTracks` mixing.
11. Add `videocli validate`, `compile`, `render`, and `play`.
12. Add FFmpeg integration tests and golden example coverage.

## References

- YAML package: https://pkg.go.dev/go.yaml.in/yaml/v3
- JSON Schema validator: https://pkg.go.dev/github.com/santhosh-tekuri/jsonschema/v6
- Cobra CLI package: https://pkg.go.dev/github.com/spf13/cobra
- Go cmp package: https://pkg.go.dev/github.com/google/go-cmp/cmp
- FFmpeg command documentation: https://www.ffmpeg.org/ffmpeg.html
- FFmpeg filter documentation: https://www.ffmpeg.org/ffmpeg-filters.html
