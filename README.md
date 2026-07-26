# video-spec

`video-spec` is a descriptive (as opposed to imperative) YAML specification to deterministically describe a video output. See `./spec` for the actual spec.

`videolib` is an official Go implementation of `video-spec` capable of translating a `video-spec` to FFmpeg commands. 

`videocli` is a CLI powered by `videolib` to easily create or play a `video-spec` file on the commandline:

```sh
# play a video-spec
cat sample.vspec | videocli | ffplay

# convert a video-spec file to an mp4 file
cat sample.vspec | videocli -o out.mp4 | ffmpeg
```

Together, these tools create a rich video generation ecosystem. Here's an example use-case:

1. In a web-app:
   1. Users provide a list of video assets 
   2. And then write a prompt to describe what they'd like to do with the input videos
2. The web-app generates a `video-spec` using an LLM provider and sends the `video-spec` to a backend worker for processing
3. The backend worker uses `videolib` to generate an ffmpeg command and creates a video
4. The video is then sent to the web-app where the user can video the output


I've thought of a few examples I'll share below:

```yaml
# 1. Do nothing
assets:
  - label: vid
    path:  ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
```


```yaml
# 2. Trim
assets:
  - label: vid
    path:  ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
    from: "00:05:00"
    to:   "00:15:03"
```


```yaml
# 3. Apply fade in and out
assets:
  - label: vid
    path:  ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
    from: "00:05:00"
    to:   "00:15:03"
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


```yaml
# 4. Cross-fade
assets:
  - label: vid
    path:  ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
    from: "00:05:00"
    to:   "00:15:00"
    effects:
      - type: crossfadeout
        duration: 2s
        applyToAudio: true
  - label: xfade1
    type: transition
    effects:
      - type: xfade
        duration: 2s
  - label: s2
    type: video
    asset: vid
    from: "00:20:00"
    to:   "00:25:00"
    effects:
      - type: crossfadein
        duration: 2s
        applyToAudio: true
```


```yaml
# 4. Cross-fade example with an explicit timeline
assets:
  - label: vid
    path:  ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
    from: "00:05:00"
    to:   "00:15:00"
    effects:
      - type: crossfadeout
        duration: 2s
        applyToAudio: true
  - label: xfade1
    type: transition
    effects:
      - type: xfade
        duration: 2s
  - label: s2
    type: video
    asset: vid
    from: "00:20:00"
    to:   "00:25:00"
    effects:
      - type: crossfadein
        duration: 2s
        applyToAudio: true
transitions:
  xfade1:
    type: xfade
    duration: 2s
timeline:
  main: #arbitraty timeline name
    - scene: s1
    - transition: xfade1
```


```yaml
# 5. Image with audio
assets:
  - label: vid
    type:  image
    path:  ./vid.mp4
  - label: aud
    type:  audio
scenes:
  - label: s1
    type: image
    duration: 1m5s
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
