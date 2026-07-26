# Samples

Run these commands from the repository root. Samples `01` through `07` use the
real `./devassets/vid/sintel.mp4` input. Sample `08` uses fictitious image and audio
assets listed below.

The samples set `videoCodec: libopenh264` because the local FFmpeg build used
for smoke testing provides OpenH264 but not `libx264`. If your FFmpeg has
`libx264`, you can switch the sample `output.videoCodec` values to `libx264`.

## 01-pass-through.vspec

Renders the full Sintel input with default video/audio handling.

```sh
go run ./cmd/videocli play samples/01-pass-through.vspec
```

## 02-trim.vspec

Renders a 15 second excerpt from Sintel.

```sh
go run ./cmd/videocli play samples/02-trim.vspec
```

## 03-fades.vspec

Renders a trimmed excerpt with video and audio fade in/out effects.

```sh
go run ./cmd/videocli play samples/03-fades.vspec
```

## 04-crossfade.vspec

Renders two Sintel excerpts joined with an `xfade` video transition and
`acrossfade` audio transition.

```sh
go run ./cmd/videocli play samples/04-crossfade.vspec
```

## 05-title-card.vspec

Renders a generated black title card with text, then cuts to a Sintel excerpt.

```sh
go run ./cmd/videocli play samples/05-title-card.vspec
```

## 06-audio-bed.vspec

Renders one Sintel excerpt as the visual layer and mixes in a quieter audio bed
from another point in the same Sintel file.

```sh
go run ./cmd/videocli play samples/06-audio-bed.vspec
```

## 07-overlay.vspec

Renders a picture-in-picture style overlay using Sintel as both the main video
and inset video, plus a short text caption.

```sh
go run ./cmd/videocli play samples/07-overlay.vspec
```

## 08-image-audio-fictitious.vspec

Renders an image scene with a logo overlay, caption, and audio bed. This sample
is valid, but it will only render after these assets exist:

- `./samples/assets/title-slide.png`
- `./samples/assets/logo.png`
- `./samples/assets/music.wav`

```sh
go run ./cmd/videocli play samples/08-image-audio-fictitious.vspec
```

## Inspect Commands

To inspect the generated FFmpeg command instead of rendering:

```sh
go run ./cmd/videocli compile samples/04-crossfade.vspec -o /tmp/video-spec-04-crossfade.mp4
```
