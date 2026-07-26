# video-spec v1

`video-spec` is a descriptive YAML format for deterministic video generation. A renderer such as `videolib` reads the YAML document, resolves assets and timeline references, then produces a concrete render plan such as an FFmpeg command.

The companion schema is [`video-spec.v1.schema.yaml`](./video-spec.v1.schema.yaml). It is a YAML-serialized JSON Schema intended for editor support and basic validation.

## Minimal shape

```yaml
$schema: ./video-spec.v1.schema.yaml
version: "1.0"
assets:
  - label: vid
    type: video
    path: ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
```

Top-level fields:

- `version`: required schema version. Quote it as `"1.0"`.
- `assets`: required list of input media. It may be empty for generated-only videos.
- `scenes`: required list of renderable segments.
- `transitions`: optional map of reusable named transitions.
- `timeline`: optional map of named ordered timelines. `main` is the default render target.
- `audioTracks`: optional audio layers mixed over the rendered timeline.
- `output`: optional render settings.
- `metadata`: optional authoring metadata ignored by renderers.

If `timeline` is omitted, scenes render in the order listed. If `output` is omitted, the renderer may use implementation defaults, but those defaults should be stable and documented by that renderer.

## References and labels

Labels identify assets, scenes, audio tracks, and transitions. Labels must match:

```text
^[A-Za-z_][A-Za-z0-9_-]*$
```

The schema validates the shape of references but cannot verify that a referenced label exists. A renderer or semantic validator must check:

- asset labels are unique
- scene labels are unique
- transition names are unique
- every `asset`, `scene`, and `transition` reference points to an existing item
- referenced asset media types are compatible with their use

## Time values

Source timestamps such as `from` and `to` may use either timecodes or durations:

```yaml
from: "00:05:00"
to: "00:15:03.500"
```

Durations use compact units and may combine units:

```yaml
duration: 500ms
duration: 0.5s
duration: 5s
duration: 1m5s
```

Use quoted strings for timecodes because unquoted `00:05:00` may be interpreted differently by YAML parsers.

## Assets

Assets declare reusable media inputs.

```yaml
assets:
  - label: interview
    type: video
    path: ./input/interview.mp4
  - label: music
    type: audio
    path: ./input/music.wav
  - label: logo
    type: image
    path: ./input/logo.png
```

Fields:

- `label`: required stable reference name.
- `type`: `video`, `audio`, or `image`. Defaults to `video` if omitted.
- `path`: required local or renderer-resolvable path.
- `metadata`: optional free-form object.

## Scenes

Scenes are ordered renderable segments. Supported scene types are `video`, `image`, `color`, and `transition`.

Video scene:

```yaml
scenes:
  - label: intro_clip
    type: video
    asset: interview
    from: "00:00:15"
    to: "00:01:05"
```

Image scene:

```yaml
scenes:
  - label: title_card
    type: image
    asset: title_image
    duration: 5s
```

Generated color scene:

```yaml
scenes:
  - label: black_pause
    type: color
    color: black
    duration: 1s
```

Transition scene:

```yaml
scenes:
  - label: xfade_between_clips
    type: transition
    effects:
      - type: xfade
        duration: 2s
```

## Effects

Effects are declarative operations applied to a scene or audio track. The v1 schema includes common use cases needed for early examples and FFmpeg generation.

Fade in and out:

```yaml
effects:
  - type: fadein
    color: black
    duration: 5s
    applyToAudio: true
  - type: fadeout
    color: black
    duration: 0.5s
    applyToAudio: false
```

Crossfade boundaries:

```yaml
effects:
  - type: crossfadeout
    duration: 2s
    applyToAudio: true
```

Logo overlay:

```yaml
effects:
  - type: overlay
    asset: logo
    position: top-right
    width: 120px
    opacity: 0.9
```

Text overlay:

```yaml
effects:
  - type: text
    text: "Chapter 1"
    position: bottom-left
    start: 1s
    duration: 4s
    size: 48
    color: white
```

Volume adjustment:

```yaml
effects:
  - type: volume
    level: 0.35
```

Positions may be named anchors such as `center`, `top-left`, or `bottom-right`, or explicit coordinates:

```yaml
position:
  x: 5%
  y: 90%
  anchor: bottom-left
```

## Timelines and transitions

For simple edits, omit `timeline` and let scenes render in list order. Use an explicit timeline when a spec needs reusable transitions or multiple named timelines.

```yaml
transitions:
  smooth:
    type: xfade
    duration: 2s
    style: fade
    applyToAudio: true

timeline:
  main:
    - scene: s1
    - transition: smooth
    - scene: s2
```

Transition duration must be compatible with adjacent scenes. The schema validates transition shape; renderers must validate whether the neighboring scenes can support the requested overlap.

## Audio tracks

Use `audioTracks` for music beds, narration, and other audio mixed across the rendered timeline.

```yaml
audioTracks:
  - label: bed
    asset: music
    from: "00:00:30"
    start: 0s
    duration: 45s
    volume: 0.25
    effects:
      - type: fadein
        duration: 2s
      - type: fadeout
        duration: 3s
```

Audio track references should point to `audio` or `video` assets with audio streams.

## Output

`output` describes target render settings.

```yaml
output:
  format: mp4
  width: 1920
  height: 1080
  frameRate: 30
  backgroundColor: black
  videoCodec: h264
  audioCodec: aac
```

Renderers should document their defaults for omitted output fields.

## Use-case examples

### Pass-through video

```yaml
version: "1.0"
assets:
  - label: vid
    path: ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
```

### Trim a clip

```yaml
version: "1.0"
assets:
  - label: vid
    type: video
    path: ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
    from: "00:05:00"
    to: "00:15:03"
```

### Trim with fades

```yaml
version: "1.0"
assets:
  - label: vid
    type: video
    path: ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
    from: "00:05:00"
    to: "00:15:03"
    effects:
      - type: fadein
        color: black
        duration: 5s
        applyToAudio: true
      - type: fadeout
        color: black
        duration: 0.5s
        applyToAudio: false
```

### Crossfade two clips

```yaml
version: "1.0"
assets:
  - label: vid
    type: video
    path: ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
    from: "00:05:00"
    to: "00:15:00"
    effects:
      - type: crossfadeout
        duration: 2s
        applyToAudio: true
  - label: s2
    type: video
    asset: vid
    from: "00:20:00"
    to: "00:25:00"
    effects:
      - type: crossfadein
        duration: 2s
        applyToAudio: true
transitions:
  xfade1:
    type: xfade
    duration: 2s
timeline:
  main:
    - scene: s1
    - transition: xfade1
    - scene: s2
```

### Image with audio, logo, and caption

```yaml
version: "1.0"
assets:
  - label: slide
    type: image
    path: ./slide.png
  - label: logo
    type: image
    path: ./logo.png
  - label: music
    type: audio
    path: ./music.wav
scenes:
  - label: still
    type: image
    asset: slide
    duration: 1m5s
    effects:
      - type: fadein
        color: black
        duration: 5s
      - type: overlay
        asset: logo
        position: top-right
        width: 96px
      - type: text
        text: "Launch recap"
        position: bottom-left
        duration: 8s
        size: 56
audioTracks:
  - asset: music
    start: 0s
    duration: 1m5s
    volume: 0.4
```
