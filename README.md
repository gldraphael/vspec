# video-spec

`video-spec` is a descriptive (as opposed to imperative) YAML specification to deterministically describe a video output.

The latest spec lives in [spec/video-spec.v1.md](./spec/video-spec.v1.md).

`videolib` is an official Go implementation of `video-spec` capable of translating a `video-spec` to FFmpeg commands. 

`videocli` is a CLI powered by `videolib` to easily render or play a `video-spec` file from the commandline.

## Example Spec

```yaml
version: "1.0"
assets:
  - label: vid
    type: video
    path: ./vid.mp4
scenes:
  - label: intro
    type: video
    asset: vid
    from: "00:00:05"
    to: "00:00:20"
    effects:
      - type: fadein
        duration: 1s
        applyToAudio: true
      - type: fadeout
        duration: 1s
        applyToAudio: true
output:
  format: mp4
  width: 1920
  height: 1080
  frameRate: 30
```

Check the [./samples](./samples/) folder for more.

## Development Assets

Development asset downloads are listed in
[scripts/devassets.json](./scripts/devassets.json). These are used in the samples and are handy during development.

Download the development assets from the repository root:

```sh
./scripts/download-devassets.py
```

## CLI Usage

Run the CLI from this repository:

```sh
go run ./cmd/videocli --help
```

Validate a spec:

```sh
go run ./cmd/videocli validate sample.vspec
```

Print a runnable FFmpeg command:

```sh
go run ./cmd/videocli compile sample.vspec -o out.mp4
```

Print the command as JSON argv instead of a shell string:

```sh
go run ./cmd/videocli compile sample.vspec -o out.mp4 --format json
```

Render directly with FFmpeg:

```sh
go run ./cmd/videocli render sample.vspec -o out.mp4
```

Render and play with `ffplay`:

```sh
go run ./cmd/videocli play sample.vspec
```

Read from stdin by omitting the file or using `-`:

```sh
go run ./cmd/videocli validate -
```

`render` and `play` probe assets with `ffprobe` by default. `compile` does not
probe by default, but you can enable probing when durations or audio stream
presence need to come from real media files:

```sh
go run ./cmd/videocli compile sample.vspec -o out.mp4 --probe
```

Useful flags:

- `--timeline main`: choose a named timeline.
- `--ffmpeg /path/to/ffmpeg`: use a specific FFmpeg binary.
- `--ffprobe /path/to/ffprobe`: use a specific ffprobe binary.
- `--stdout --container matroska`: render media to stdout for tools that accept
  streamed input.

## Library Usage

Import the root package. The package name is `videolib`.

```go
import videolib "github.com/gldraphael/video-spec"
```

Decode and validate a spec:

```go
package main

import (
	"fmt"
	"os"

	videolib "github.com/gldraphael/video-spec"
)

func main() {
	f, err := os.Open("sample.vspec")
	if err != nil {
		panic(err)
	}
	defer f.Close()

	spec, diags, err := videolib.Decode(f, videolib.DecodeOptions{
		Filename: "sample.vspec",
	})
	if len(diags) > 0 {
		_ = diags.WriteTo(os.Stderr)
	}
	if err != nil {
		panic(err)
	}

	diags = videolib.Validate(spec, videolib.ValidateOptions{})
	if len(diags) > 0 {
		_ = diags.WriteTo(os.Stderr)
	}
	if diags.HasErrors() {
		os.Exit(1)
	}

	fmt.Println("ok")
}
```

Compile a spec to an FFmpeg command:

```go
package main

import (
	"context"
	"fmt"
	"os"

	videolib "github.com/gldraphael/video-spec"
)

func main() {
	specFile, err := os.Open("sample.vspec")
	if err != nil {
		panic(err)
	}
	defer specFile.Close()

	spec, diags, err := videolib.Decode(specFile, videolib.DecodeOptions{})
	if len(diags) > 0 {
		_ = diags.WriteTo(os.Stderr)
	}
	if err != nil {
		panic(err)
	}

	plan, diags, err := videolib.Compile(context.Background(), spec, videolib.CompileOptions{
		OutputPath: "out.mp4",
		Probe:      videolib.FFProbeProvider{Path: "ffprobe"},
	})
	if len(diags) > 0 {
		_ = diags.WriteTo(os.Stderr)
	}
	if err != nil {
		panic(err)
	}

	fmt.Println(videolib.ShellCommand(plan.Command))
}
```

Run the command directly without shell parsing:

```go
err := videolib.Run(context.Background(), plan.Command, videolib.RunOptions{
	Stdout: os.Stdout,
	Stderr: os.Stderr,
})
```

## Notes

`videolib` stores commands as a binary path plus `[]string` arguments. This is
safer than building one shell string because FFmpeg filter escaping and shell
escaping are separate concerns. Use `videolib.ShellCommand` or
`videocli compile --format shell` when you want a display string to inspect or
copy into a terminal.
