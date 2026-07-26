package videolib

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CompileOptions controls FFmpeg command generation.
type CompileOptions struct {
	Timeline   string
	OutputPath string
	FFmpegPath string
	Probe      ProbeProvider
	Defaults   Defaults
}

// Compile validates and compiles a spec to an FFmpeg command plan.
func Compile(ctx context.Context, spec *Spec, opts CompileOptions) (*Plan, Diagnostics, error) {
	diags := Validate(spec, ValidateOptions{Timeline: opts.Timeline})
	if diags.HasErrors() {
		return nil, diags, diags
	}

	c := newCompiler(ctx, spec, opts)
	plan := c.compile()
	if c.diags.HasErrors() {
		return nil, c.diags, c.diags
	}
	return plan, c.diags, nil
}

type compiler struct {
	ctx       context.Context
	spec      *Spec
	opts      CompileOptions
	settings  RenderSettings
	assets    map[string]Asset
	infos     map[string]MediaInfo
	probeErrs map[string]error
	args      []string
	graph     []string
	inputs    int
	labels    int
	diags     Diagnostics
}

type timelinePart struct {
	Scene      *Scene
	Transition *Transition
	Label      string
}

type compiledScene struct {
	Label    string
	Video    string
	Audio    string
	Duration DurationValue
}

func newCompiler(ctx context.Context, spec *Spec, opts CompileOptions) *compiler {
	settings := renderSettings(spec.Output, opts.Defaults)
	ffmpegPath := opts.FFmpegPath
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	assets := map[string]Asset{}
	for _, asset := range spec.Assets {
		asset.Type = assetType(asset)
		assets[asset.Label] = asset
	}
	return &compiler{
		ctx:       ctx,
		spec:      spec,
		opts:      opts,
		settings:  settings,
		assets:    assets,
		infos:     map[string]MediaInfo{},
		probeErrs: map[string]error{},
		args:      []string{"-hide_banner", "-y"},
	}
}

func (c *compiler) compile() *Plan {
	parts := c.resolveTimeline()
	if c.diags.HasErrors() {
		return nil
	}

	sceneResults := map[string]compiledScene{}
	for _, part := range parts {
		if part.Scene == nil {
			continue
		}
		result := c.compileScene(*part.Scene, part.Label)
		sceneResults[part.Label] = result
	}
	if c.diags.HasErrors() {
		return nil
	}

	vout, aout, totalDuration := c.stitchTimeline(parts, sceneResults)
	if c.diags.HasErrors() {
		return nil
	}
	aout = c.mixAudioTracks(aout, totalDuration)
	if c.diags.HasErrors() {
		return nil
	}

	c.args = append(c.args,
		"-filter_complex", strings.Join(c.graph, ";"),
		"-map", "["+vout+"]",
		"-map", "["+aout+"]",
		"-c:v", c.settings.VideoCodec,
		"-c:a", c.settings.AudioCodec,
		"-r", formatFloat(c.settings.FrameRate),
	)

	outputPath := c.opts.OutputPath
	if outputPath == "" {
		outputPath = "out." + c.settings.Format
	}
	if outputPath == "-" {
		c.args = append(c.args, "-f", c.settings.Format)
	}
	if c.settings.Format == "mp4" && outputPath != "-" {
		c.args = append(c.args, "-movflags", "+faststart")
	}
	c.args = append(c.args, outputPath)

	ffmpegPath := c.opts.FFmpegPath
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	return &Plan{
		Command:  Command{Path: ffmpegPath, Args: c.args},
		Settings: c.settings,
	}
}

func renderSettings(output *Output, defaults Defaults) RenderSettings {
	if defaults == (Defaults{}) {
		defaults = DefaultSettings()
	}
	settings := RenderSettings{
		Format:          defaults.Format,
		Width:           defaults.Width,
		Height:          defaults.Height,
		FrameRate:       defaults.FrameRate,
		BackgroundColor: defaults.BackgroundColor,
		SampleRate:      defaults.SampleRate,
		VideoCodec:      defaults.VideoCodec,
		AudioCodec:      defaults.AudioCodec,
	}
	if settings.Format == "" {
		settings.Format = "mp4"
	}
	if settings.Width == 0 {
		settings.Width = 1920
	}
	if settings.Height == 0 {
		settings.Height = 1080
	}
	if settings.FrameRate == 0 {
		settings.FrameRate = 30
	}
	if settings.BackgroundColor == "" {
		settings.BackgroundColor = "black"
	}
	if settings.SampleRate == 0 {
		settings.SampleRate = 48000
	}
	if output != nil {
		if output.Format != "" {
			settings.Format = output.Format
		}
		if output.Width != 0 {
			settings.Width = output.Width
		}
		if output.Height != 0 {
			settings.Height = output.Height
		}
		if output.FrameRate != 0 {
			settings.FrameRate = output.FrameRate
		}
		if output.BackgroundColor != "" {
			settings.BackgroundColor = output.BackgroundColor
		}
		if output.SampleRate != 0 {
			settings.SampleRate = output.SampleRate
		}
		if output.VideoCodec != "" {
			settings.VideoCodec = output.VideoCodec
		}
		if output.AudioCodec != "" {
			settings.AudioCodec = output.AudioCodec
		}
	}
	if settings.VideoCodec == "" {
		switch settings.Format {
		case "webm":
			settings.VideoCodec = "libvpx-vp9"
		default:
			settings.VideoCodec = "libx264"
		}
	}
	if settings.AudioCodec == "" {
		switch settings.Format {
		case "webm":
			settings.AudioCodec = "libopus"
		default:
			settings.AudioCodec = "aac"
		}
	}
	return settings
}

func (c *compiler) resolveTimeline() []timelinePart {
	var parts []timelinePart
	timelineName := c.opts.Timeline
	if timelineName == "" {
		timelineName = "main"
	}

	if len(c.spec.Timeline) > 0 {
		scenes := map[string]*Scene{}
		for i := range c.spec.Scenes {
			scenes[c.spec.Scenes[i].Label] = &c.spec.Scenes[i]
		}
		for i, item := range c.spec.Timeline[timelineName] {
			path := fmt.Sprintf("/timeline/%s/%d", escapeJSONPointer(timelineName), i)
			if item.Scene != "" {
				scene := scenes[item.Scene]
				if scene == nil {
					c.addError(path+"/scene", fmt.Sprintf("unknown scene %q", item.Scene))
					continue
				}
				parts = append(parts, timelinePart{Scene: scene, Label: scene.Label})
				continue
			}
			if item.Transition != "" {
				transition, ok := c.spec.Transitions[item.Transition]
				if !ok {
					c.addError(path+"/transition", fmt.Sprintf("unknown transition %q", item.Transition))
					continue
				}
				transition = defaultTransition(transition)
				parts = append(parts, timelinePart{Transition: &transition, Label: item.Transition})
			}
		}
		return parts
	}

	for i := range c.spec.Scenes {
		scene := &c.spec.Scenes[i]
		if scene.Type == "transition" {
			transition, ok := c.transitionFromScene(*scene)
			if !ok {
				c.addError(fmt.Sprintf("/scenes/%d", i), "transition scene does not contain a supported transition")
				continue
			}
			parts = append(parts, timelinePart{Transition: &transition, Label: scene.Label})
			continue
		}
		parts = append(parts, timelinePart{Scene: scene, Label: scene.Label})
	}
	return parts
}

func (c *compiler) transitionFromScene(scene Scene) (Transition, bool) {
	if scene.Transition != "" {
		transition, ok := c.spec.Transitions[scene.Transition]
		return defaultTransition(transition), ok
	}
	for _, effect := range scene.Effects {
		if effect.Type == "xfade" {
			return defaultTransition(Transition{
				Type:         "xfade",
				Duration:     effect.Duration,
				Style:        effect.Style,
				ApplyToAudio: effect.ApplyToAudio,
			}), true
		}
	}
	return Transition{}, false
}

func defaultTransition(t Transition) Transition {
	if t.Type == "" {
		t.Type = "xfade"
	}
	if t.Style == "" {
		t.Style = "fade"
	}
	if t.ApplyToAudio == nil {
		v := true
		t.ApplyToAudio = &v
	}
	return t
}

func (c *compiler) compileScene(scene Scene, label string) compiledScene {
	switch scene.Type {
	case "video":
		return c.compileVideoScene(scene, label)
	case "image":
		return c.compileImageScene(scene, label)
	case "color":
		return c.compileColorScene(scene, label)
	default:
		c.addError("/scenes", fmt.Sprintf("unsupported scene type %q", scene.Type))
		return compiledScene{Label: label}
	}
}

func (c *compiler) compileVideoScene(scene Scene, label string) compiledScene {
	asset := c.assets[scene.Asset]
	input := c.addInput(nil, asset.Path)
	duration := c.sceneDuration(scene, asset)
	speed := sceneSpeed(scene)
	if duration.Known && speed != 1 {
		duration.Value = time.Duration(float64(duration.Value) / speed)
	}

	vfilters := c.videoTrimFilters(scene)
	vfilters = append(vfilters, setPTSFilter(speed))
	vfilters = append(vfilters, c.videoNormalizeFilters()...)
	vfilters = append(vfilters, c.videoFadeFilters(scene, duration)...)
	vlabel := c.newLabel("scenev")
	c.addFilter(fmt.Sprintf("[%d:v]%s[%s]", input, strings.Join(vfilters, ","), vlabel))

	info, infoKnown := c.mediaInfo(asset)
	hasAudio := true
	if infoKnown {
		hasAudio = info.HasAudio
	}
	var alabel string
	if hasAudio {
		afilters := c.audioTrimFilters(scene)
		afilters = append(afilters, "asetpts=PTS-STARTPTS")
		afilters = append(afilters, atempoFilters(speed)...)
		afilters = append(afilters, c.audioNormalizeFilters()...)
		afilters = append(afilters, c.audioEffectFilters(scene.Effects, duration)...)
		alabel = c.newLabel("scenea")
		c.addFilter(fmt.Sprintf("[%d:a]%s[%s]", input, strings.Join(afilters, ","), alabel))
	} else {
		alabel = c.compileSilence(duration, "/scenes/"+escapeJSONPointer(scene.Label))
	}

	vlabel = c.applyVisualEffects(vlabel, scene, duration)
	return compiledScene{Label: label, Video: vlabel, Audio: alabel, Duration: duration}
}

func (c *compiler) compileImageScene(scene Scene, label string) compiledScene {
	duration, err := ParseDuration(scene.Duration)
	if err != nil {
		c.addError("/scenes/"+escapeJSONPointer(scene.Label)+"/duration", err.Error())
		return compiledScene{Label: label}
	}
	input := c.addInput([]string{"-loop", "1", "-t", ffSeconds(duration)}, c.assets[scene.Asset].Path)
	vfilters := []string{"trim=duration=" + ffSeconds(duration), "setpts=PTS-STARTPTS"}
	vfilters = append(vfilters, c.videoNormalizeFilters()...)
	vfilters = append(vfilters, c.videoFadeFilters(scene, DurationValue{Value: duration, Known: true})...)
	vlabel := c.newLabel("scenev")
	c.addFilter(fmt.Sprintf("[%d:v]%s[%s]", input, strings.Join(vfilters, ","), vlabel))
	vlabel = c.applyVisualEffects(vlabel, scene, DurationValue{Value: duration, Known: true})
	alabel := c.compileSilence(DurationValue{Value: duration, Known: true}, "/scenes/"+escapeJSONPointer(scene.Label))
	return compiledScene{Label: label, Video: vlabel, Audio: alabel, Duration: DurationValue{Value: duration, Known: true}}
}

func (c *compiler) compileColorScene(scene Scene, label string) compiledScene {
	duration, err := ParseDuration(scene.Duration)
	if err != nil {
		c.addError("/scenes/"+escapeJSONPointer(scene.Label)+"/duration", err.Error())
		return compiledScene{Label: label}
	}
	vlabel := c.newLabel("scenev")
	c.addFilter(fmt.Sprintf("color=c=%s:s=%dx%d:r=%s:d=%s,format=yuv420p[%s]",
		escapeFilterValue(scene.Color),
		c.settings.Width,
		c.settings.Height,
		formatFloat(c.settings.FrameRate),
		ffSeconds(duration),
		vlabel,
	))
	vlabel = c.applyVisualEffects(vlabel, scene, DurationValue{Value: duration, Known: true})
	alabel := c.compileSilence(DurationValue{Value: duration, Known: true}, "/scenes/"+escapeJSONPointer(scene.Label))
	return compiledScene{Label: label, Video: vlabel, Audio: alabel, Duration: DurationValue{Value: duration, Known: true}}
}

func (c *compiler) sceneDuration(scene Scene, asset Asset) DurationValue {
	if scene.Duration != "" {
		d, err := ParseDuration(scene.Duration)
		if err != nil {
			c.addError("/scenes/"+escapeJSONPointer(scene.Label)+"/duration", err.Error())
			return DurationValue{}
		}
		return DurationValue{Value: d, Known: true}
	}
	from, hasFrom := parseOptionalSourceTime(scene.From)
	to, hasTo := parseOptionalSourceTime(scene.To)
	if hasTo {
		d := to - from
		if d <= 0 {
			c.addError("/scenes/"+escapeJSONPointer(scene.Label)+"/to", "to must be greater than from")
			return DurationValue{}
		}
		return DurationValue{Value: d, Known: true}
	}
	info, ok := c.mediaInfo(asset)
	if ok && info.HasDuration {
		d := info.Duration
		if hasFrom {
			d -= from
		}
		if d > 0 {
			return DurationValue{Value: d, Known: true}
		}
	}
	return DurationValue{}
}

func parseOptionalSourceTime(value string) (time.Duration, bool) {
	if value == "" {
		return 0, false
	}
	d, err := ParseSourceTime(value)
	if err != nil {
		return 0, false
	}
	return d, true
}

func sceneSpeed(scene Scene) float64 {
	if scene.Speed == nil || *scene.Speed == 0 {
		return 1
	}
	return *scene.Speed
}

func setPTSFilter(speed float64) string {
	if speed == 1 {
		return "setpts=PTS-STARTPTS"
	}
	return "setpts=(PTS-STARTPTS)/" + formatFloat(speed)
}

func (c *compiler) videoTrimFilters(scene Scene) []string {
	args := c.trimArgs(scene.From, scene.To, scene.Duration)
	if len(args) == 0 {
		return nil
	}
	return []string{"trim=" + strings.Join(args, ":")}
}

func (c *compiler) audioTrimFilters(scene Scene) []string {
	args := c.trimArgs(scene.From, scene.To, scene.Duration)
	if len(args) == 0 {
		return nil
	}
	return []string{"atrim=" + strings.Join(args, ":")}
}

func (c *compiler) trimArgs(fromValue, toValue, durationValue string) []string {
	var args []string
	if fromValue != "" {
		if from, err := ParseSourceTime(fromValue); err == nil {
			args = append(args, "start="+ffSeconds(from))
		}
	}
	if toValue != "" {
		if to, err := ParseSourceTime(toValue); err == nil {
			args = append(args, "end="+ffSeconds(to))
		}
	}
	if durationValue != "" && toValue == "" {
		if duration, err := ParseDuration(durationValue); err == nil {
			args = append(args, "duration="+ffSeconds(duration))
		}
	}
	return args
}

func (c *compiler) videoNormalizeFilters() []string {
	return []string{
		fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", c.settings.Width, c.settings.Height),
		fmt.Sprintf("pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=%s", c.settings.Width, c.settings.Height, escapeFilterValue(c.settings.BackgroundColor)),
		"setsar=1",
		"fps=" + formatFloat(c.settings.FrameRate),
		"format=yuv420p",
	}
}

func (c *compiler) audioNormalizeFilters() []string {
	return []string{
		"aresample=" + strconv.Itoa(c.settings.SampleRate),
		"aformat=sample_fmts=fltp:channel_layouts=stereo",
	}
}

func (c *compiler) videoFadeFilters(scene Scene, duration DurationValue) []string {
	var filters []string
	for i, effect := range scene.Effects {
		switch effect.Type {
		case "fadein":
			d, ok := c.effectDuration(scene, i, effect)
			if !ok {
				continue
			}
			color := effect.Color
			if color == "" {
				color = "black"
			}
			filters = append(filters, fmt.Sprintf("fade=t=in:st=0:d=%s:color=%s", ffSeconds(d), escapeFilterValue(color)))
		case "fadeout":
			d, ok := c.effectDuration(scene, i, effect)
			if !ok {
				continue
			}
			if !duration.Known {
				c.addError(effectPath(scene, i)+"/duration", "fadeout requires a known scene duration")
				continue
			}
			start := duration.Value - d
			if start < 0 {
				c.addError(effectPath(scene, i)+"/duration", "fadeout duration exceeds scene duration")
				continue
			}
			color := effect.Color
			if color == "" {
				color = "black"
			}
			filters = append(filters, fmt.Sprintf("fade=t=out:st=%s:d=%s:color=%s", ffSeconds(start), ffSeconds(d), escapeFilterValue(color)))
		}
	}
	return filters
}

func (c *compiler) audioEffectFilters(effects []Effect, duration DurationValue) []string {
	var filters []string
	for i, effect := range effects {
		switch effect.Type {
		case "fadein":
			if !boolDefault(effect.ApplyToAudio, false) {
				continue
			}
			d, ok := c.effectDurationByPath("/effects/"+strconv.Itoa(i), effect)
			if ok {
				filters = append(filters, fmt.Sprintf("afade=t=in:st=0:d=%s", ffSeconds(d)))
			}
		case "fadeout":
			if !boolDefault(effect.ApplyToAudio, false) {
				continue
			}
			d, ok := c.effectDurationByPath("/effects/"+strconv.Itoa(i), effect)
			if !ok {
				continue
			}
			if !duration.Known {
				c.addError("/effects/"+strconv.Itoa(i)+"/duration", "audio fadeout requires a known scene duration")
				continue
			}
			start := duration.Value - d
			if start < 0 {
				c.addError("/effects/"+strconv.Itoa(i)+"/duration", "fadeout duration exceeds scene duration")
				continue
			}
			filters = append(filters, fmt.Sprintf("afade=t=out:st=%s:d=%s", ffSeconds(start), ffSeconds(d)))
		case "volume":
			if effect.Level == nil {
				continue
			}
			filters = append(filters, volumeFilter(effect))
		}
	}
	return filters
}

func (c *compiler) effectDuration(scene Scene, index int, effect Effect) (time.Duration, bool) {
	return c.effectDurationByPath(effectPath(scene, index), effect)
}

func (c *compiler) effectDurationByPath(path string, effect Effect) (time.Duration, bool) {
	d, err := ParseDuration(effect.Duration)
	if err != nil {
		c.addError(path+"/duration", err.Error())
		return 0, false
	}
	return d, true
}

func effectPath(scene Scene, index int) string {
	return "/scenes/" + escapeJSONPointer(scene.Label) + "/effects/" + strconv.Itoa(index)
}

func volumeFilter(effect Effect) string {
	level := formatFloat(floatDefault(effect.Level, 1))
	if effect.Start == "" || effect.Duration == "" {
		return "volume=volume=" + level
	}
	start, startOK := parseOptionalDuration(effect.Start)
	duration, durationOK := parseOptionalDuration(effect.Duration)
	if !startOK || !durationOK {
		return "volume=volume=" + level
	}
	end := start + duration
	return fmt.Sprintf("volume=volume=%s:enable='between(t,%s,%s)'", level, ffSeconds(start), ffSeconds(end))
}

func parseOptionalDuration(value string) (time.Duration, bool) {
	if value == "" {
		return 0, false
	}
	d, err := ParseDuration(value)
	if err != nil {
		return 0, false
	}
	return d, true
}

func (c *compiler) applyVisualEffects(input string, scene Scene, duration DurationValue) string {
	type visualEffect struct {
		Effect Effect
		Index  int
	}
	var effects []visualEffect
	for i, effect := range scene.Effects {
		if effect.Type == "overlay" || effect.Type == "text" {
			effects = append(effects, visualEffect{Effect: effect, Index: i})
		}
	}
	sort.SliceStable(effects, func(i, j int) bool {
		left := intDefault(effects[i].Effect.Layer, 0)
		right := intDefault(effects[j].Effect.Layer, 0)
		if left == right {
			return effects[i].Index < effects[j].Index
		}
		return left < right
	})

	current := input
	for _, item := range effects {
		switch item.Effect.Type {
		case "overlay":
			current = c.applyOverlay(current, scene, item.Index, item.Effect)
		case "text":
			current = c.applyText(current, scene, item.Index, item.Effect)
		}
	}
	_ = duration
	return current
}

func (c *compiler) applyOverlay(base string, scene Scene, index int, effect Effect) string {
	asset := c.assets[effect.Asset]
	if asset.Path == "" {
		c.addError(effectPath(scene, index)+"/asset", fmt.Sprintf("unknown asset %q", effect.Asset))
		return base
	}
	var opts []string
	if assetType(asset) == "image" {
		opts = append(opts, "-loop", "1")
	}
	input := c.addInput(opts, asset.Path)
	overlayLabel := c.newLabel("overlay")
	filters := []string{"format=rgba"}
	if effect.Width != nil || effect.Height != nil {
		filters = append(filters, overlayScaleFilter(effect.Width, effect.Height))
	}
	if effect.Opacity != nil && *effect.Opacity < 1 {
		filters = append(filters, "colorchannelmixer=aa="+formatFloat(*effect.Opacity))
	}
	c.addFilter(fmt.Sprintf("[%d:v]%s[%s]", input, strings.Join(filters, ","), overlayLabel))

	out := c.newLabel("scenev")
	x, y := overlayPosition(effect.Position)
	filter := fmt.Sprintf("[%s][%s]overlay=x=%s:y=%s", base, overlayLabel, x, y)
	if enable := enableExpression(effect.Start, effect.Duration); enable != "" {
		filter += ":enable='" + enable + "'"
	}
	filter += "[" + out + "]"
	c.addFilter(filter)
	return out
}

func overlayScaleFilter(width, height any) string {
	w := dimensionExpr(width, "iw")
	h := dimensionExpr(height, "ih")
	if w == "" {
		w = "-1"
	}
	if h == "" {
		h = "-1"
	}
	return "scale=" + w + ":" + h
}

func dimensionExpr(value any, base string) string {
	switch v := value.(type) {
	case nil:
		return ""
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float64:
		return formatFloat(v)
	case string:
		if strings.HasSuffix(v, "px") {
			return strings.TrimSuffix(v, "px")
		}
		if strings.HasSuffix(v, "%") {
			number := strings.TrimSuffix(v, "%")
			f, err := strconv.ParseFloat(number, 64)
			if err == nil {
				return fmt.Sprintf("%s*%s", base, formatFloat(f/100))
			}
		}
		return v
	default:
		return fmt.Sprint(v)
	}
}

func (c *compiler) applyText(base string, scene Scene, index int, effect Effect) string {
	out := c.newLabel("scenev")
	x, y := textPosition(effect.Position)
	size := intDefault(effect.Size, 48)
	color := effect.Color
	if color == "" {
		color = "white"
	}
	filter := fmt.Sprintf("[%s]drawtext=text='%s':x=%s:y=%s:fontsize=%d:fontcolor=%s",
		base,
		escapeFilterValue(effect.Text),
		x,
		y,
		size,
		escapeFilterValue(color),
	)
	if effect.Font != "" {
		filter += ":fontfile='" + escapeFilterValue(effect.Font) + "'"
	}
	if effect.BackgroundColor != "" {
		filter += ":box=1:boxcolor=" + escapeFilterValue(effect.BackgroundColor)
	}
	if enable := enableExpression(effect.Start, effect.Duration); enable != "" {
		filter += ":enable='" + enable + "'"
	}
	filter += "[" + out + "]"
	c.addFilter(filter)
	_ = scene
	_ = index
	return out
}

func enableExpression(startValue, durationValue string) string {
	if startValue == "" && durationValue == "" {
		return ""
	}
	start := time.Duration(0)
	if startValue != "" {
		parsed, ok := parseOptionalDuration(startValue)
		if ok {
			start = parsed
		}
	}
	if durationValue == "" {
		return fmt.Sprintf("gte(t,%s)", ffSeconds(start))
	}
	duration, ok := parseOptionalDuration(durationValue)
	if !ok {
		return ""
	}
	return fmt.Sprintf("between(t,%s,%s)", ffSeconds(start), ffSeconds(start+duration))
}

func overlayPosition(value any) (string, string) {
	switch v := value.(type) {
	case string:
		switch v {
		case "center":
			return "(main_w-overlay_w)/2", "(main_h-overlay_h)/2"
		case "top-left":
			return "40", "40"
		case "bottom-left":
			return "40", "main_h-overlay_h-40"
		case "bottom-right":
			return "main_w-overlay_w-40", "main_h-overlay_h-40"
		default:
			return "main_w-overlay_w-40", "40"
		}
	case map[string]any:
		return coordinateExpr(v["x"], "main_w"), coordinateExpr(v["y"], "main_h")
	default:
		return "main_w-overlay_w-40", "40"
	}
}

func textPosition(value any) (string, string) {
	switch v := value.(type) {
	case string:
		switch v {
		case "center":
			return "(w-text_w)/2", "(h-text_h)/2"
		case "top-left":
			return "40", "40"
		case "top-right":
			return "w-text_w-40", "40"
		case "bottom-right":
			return "w-text_w-40", "h-text_h-40"
		default:
			return "40", "h-text_h-40"
		}
	case map[string]any:
		return coordinateExpr(v["x"], "w"), coordinateExpr(v["y"], "h")
	default:
		return "40", "h-text_h-40"
	}
}

func coordinateExpr(value any, base string) string {
	switch v := value.(type) {
	case nil:
		return "0"
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float64:
		return formatFloat(v)
	case string:
		if strings.HasSuffix(v, "px") {
			return strings.TrimSuffix(v, "px")
		}
		if strings.HasSuffix(v, "%") {
			number := strings.TrimSuffix(v, "%")
			f, err := strconv.ParseFloat(number, 64)
			if err == nil {
				return fmt.Sprintf("%s*%s", base, formatFloat(f/100))
			}
		}
		return v
	default:
		return fmt.Sprint(v)
	}
}

func (c *compiler) compileSilence(duration DurationValue, path string) string {
	if !duration.Known {
		c.addError(path, "silent audio requires a known scene duration")
		return ""
	}
	label := c.newLabel("silence")
	c.addFilter(fmt.Sprintf("anullsrc=r=%d:cl=stereo,atrim=duration=%s,asetpts=PTS-STARTPTS[%s]",
		c.settings.SampleRate,
		ffSeconds(duration.Value),
		label,
	))
	return label
}

func (c *compiler) stitchTimeline(parts []timelinePart, scenes map[string]compiledScene) (string, string, DurationValue) {
	var sceneOrder []compiledScene
	for _, part := range parts {
		if part.Scene != nil {
			sceneOrder = append(sceneOrder, scenes[part.Label])
		}
	}
	if len(sceneOrder) == 0 {
		c.addError("/scenes", "timeline has no renderable scenes")
		return "", "", DurationValue{}
	}

	hasTransition := false
	for _, part := range parts {
		if part.Transition != nil {
			hasTransition = true
			break
		}
	}
	if !hasTransition {
		return c.concatScenes(sceneOrder)
	}
	return c.xfadeScenes(parts, scenes)
}

func (c *compiler) concatScenes(scenes []compiledScene) (string, string, DurationValue) {
	if len(scenes) == 1 {
		return scenes[0].Video, scenes[0].Audio, scenes[0].Duration
	}
	var inputs strings.Builder
	total := DurationValue{Known: true}
	for _, scene := range scenes {
		inputs.WriteString("[")
		inputs.WriteString(scene.Video)
		inputs.WriteString("][")
		inputs.WriteString(scene.Audio)
		inputs.WriteString("]")
		if scene.Duration.Known {
			total.Value += scene.Duration.Value
		} else {
			total.Known = false
		}
	}
	vout := c.newLabel("mainv")
	aout := c.newLabel("maina")
	c.addFilter(fmt.Sprintf("%sconcat=n=%d:v=1:a=1[%s][%s]", inputs.String(), len(scenes), vout, aout))
	return vout, aout, total
}

func (c *compiler) xfadeScenes(parts []timelinePart, scenes map[string]compiledScene) (string, string, DurationValue) {
	var current compiledScene
	haveCurrent := false
	var pending *Transition
	pendingLabel := ""
	duration := DurationValue{}

	for _, part := range parts {
		if part.Transition != nil {
			t := *part.Transition
			pending = &t
			pendingLabel = part.Label
			continue
		}
		if part.Scene == nil {
			continue
		}
		next := scenes[part.Label]
		if !haveCurrent {
			current = next
			duration = current.Duration
			haveCurrent = true
			continue
		}
		if pending == nil {
			vout, aout, d := c.concatScenes([]compiledScene{current, next})
			current = compiledScene{Video: vout, Audio: aout, Duration: d}
			duration = d
			continue
		}
		transitionDuration, err := ParseDuration(pending.Duration)
		if err != nil {
			c.addError("/transitions/"+escapeJSONPointer(pendingLabel)+"/duration", err.Error())
			return "", "", DurationValue{}
		}
		if !duration.Known || !next.Duration.Known {
			c.addError("/timeline", "xfade requires known durations for adjacent scenes")
			return "", "", DurationValue{}
		}
		offset := duration.Value - transitionDuration
		if offset < 0 {
			c.addError("/timeline", "transition duration exceeds previous scene duration")
			return "", "", DurationValue{}
		}
		vout := c.newLabel("mainv")
		style := pending.Style
		if style == "" {
			style = "fade"
		}
		c.addFilter(fmt.Sprintf("[%s][%s]xfade=transition=%s:duration=%s:offset=%s[%s]",
			current.Video,
			next.Video,
			escapeFilterValue(style),
			ffSeconds(transitionDuration),
			ffSeconds(offset),
			vout,
		))

		aout := c.newLabel("maina")
		if boolDefault(pending.ApplyToAudio, true) {
			c.addFilter(fmt.Sprintf("[%s][%s]acrossfade=d=%s[%s]",
				current.Audio,
				next.Audio,
				ffSeconds(transitionDuration),
				aout,
			))
		} else {
			c.addFilter(fmt.Sprintf("[%s][%s]concat=n=2:v=0:a=1[%s]", current.Audio, next.Audio, aout))
		}

		duration = DurationValue{Value: duration.Value + next.Duration.Value - transitionDuration, Known: true}
		current = compiledScene{Video: vout, Audio: aout, Duration: duration}
		pending = nil
		pendingLabel = ""
	}
	if pending != nil {
		c.addError("/timeline", "timeline cannot end with a transition")
		return "", "", DurationValue{}
	}
	return current.Video, current.Audio, duration
}

func (c *compiler) mixAudioTracks(mainAudio string, totalDuration DurationValue) string {
	current := mainAudio
	for i, track := range c.spec.AudioTracks {
		trackLabel := c.compileAudioTrack(track, i, totalDuration)
		if trackLabel == "" {
			continue
		}
		out := c.newLabel("mixa")
		c.addFilter(fmt.Sprintf("[%s][%s]amix=inputs=2:duration=longest:normalize=0[%s]", current, trackLabel, out))
		current = out
	}
	return current
}

func (c *compiler) compileAudioTrack(track AudioTrack, index int, totalDuration DurationValue) string {
	asset := c.assets[track.Asset]
	info, known := c.mediaInfo(asset)
	if known && !info.HasAudio {
		c.addError(fmt.Sprintf("/audioTracks/%d/asset", index), fmt.Sprintf("asset %q has no audio stream", track.Asset))
		return ""
	}
	input := c.addInput(nil, asset.Path)
	filters := c.trackTrimFilters(track)
	filters = append(filters, "asetpts=PTS-STARTPTS")
	filters = append(filters, c.audioNormalizeFilters()...)
	volume := floatDefault(track.Volume, 1)
	if volume != 1 {
		filters = append(filters, "volume=volume="+formatFloat(volume))
	}
	filters = append(filters, c.trackEffectFilters(track, index)...)
	if track.Start != "" {
		start, ok := parseOptionalDuration(track.Start)
		if ok && start > 0 {
			ms := start.Milliseconds()
			filters = append(filters, fmt.Sprintf("adelay=%d|%d", ms, ms))
		}
	}
	if totalDuration.Known {
		filters = append(filters, "atrim=duration="+ffSeconds(totalDuration.Value))
	}
	label := c.newLabel("tracka")
	c.addFilter(fmt.Sprintf("[%d:a]%s[%s]", input, strings.Join(filters, ","), label))
	return label
}

func (c *compiler) trackTrimFilters(track AudioTrack) []string {
	args := c.trimArgs(track.From, track.To, track.Duration)
	if len(args) == 0 {
		return nil
	}
	return []string{"atrim=" + strings.Join(args, ":")}
}

func (c *compiler) trackEffectFilters(track AudioTrack, index int) []string {
	var filters []string
	for i, effect := range track.Effects {
		switch effect.Type {
		case "fadein":
			if d, ok := parseOptionalDuration(effect.Duration); ok {
				filters = append(filters, fmt.Sprintf("afade=t=in:st=0:d=%s", ffSeconds(d)))
			}
		case "fadeout":
			if d, ok := parseOptionalDuration(effect.Duration); ok {
				if track.Duration != "" {
					trackDuration, ok := parseOptionalDuration(track.Duration)
					if ok {
						start := trackDuration - d
						if start >= 0 {
							filters = append(filters, fmt.Sprintf("afade=t=out:st=%s:d=%s", ffSeconds(start), ffSeconds(d)))
						}
					}
				}
			}
		case "volume":
			if effect.Level != nil {
				filters = append(filters, volumeFilter(effect))
			}
		}
		_ = index
		_ = i
	}
	return filters
}

func (c *compiler) mediaInfo(asset Asset) (MediaInfo, bool) {
	if c.opts.Probe == nil || asset.Path == "" {
		return MediaInfo{}, false
	}
	if info, ok := c.infos[asset.Label]; ok {
		return info, true
	}
	if err, ok := c.probeErrs[asset.Label]; ok {
		_ = err
		return MediaInfo{}, false
	}
	info, err := c.opts.Probe.Probe(c.ctx, asset.Path)
	if err != nil {
		c.probeErrs[asset.Label] = err
		c.diags = append(c.diags, warningDiagnostic("/assets/"+escapeJSONPointer(asset.Label), fmt.Sprintf("probe failed for %q: %v", asset.Path, err)))
		return MediaInfo{}, false
	}
	c.infos[asset.Label] = info
	return info, true
}

func (c *compiler) addInput(options []string, path string) int {
	idx := c.inputs
	c.inputs++
	c.args = append(c.args, options...)
	c.args = append(c.args, "-i", path)
	return idx
}

func (c *compiler) addFilter(filter string) {
	if filter != "" {
		c.graph = append(c.graph, filter)
	}
}

func (c *compiler) newLabel(prefix string) string {
	label := fmt.Sprintf("%s%d", prefix, c.labels)
	c.labels++
	return label
}

func (c *compiler) addError(path, message string) {
	diag := diagnosticAt(c.spec, path, message)
	c.diags = append(c.diags, diag)
}

func atempoFilters(speed float64) []string {
	if speed == 1 {
		return nil
	}
	var filters []string
	remaining := speed
	for remaining > 2 {
		filters = append(filters, "atempo=2")
		remaining /= 2
	}
	for remaining < 0.5 {
		filters = append(filters, "atempo=0.5")
		remaining /= 0.5
	}
	filters = append(filters, "atempo="+formatFloat(remaining))
	return filters
}

func formatFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func escapeFilterValue(s string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`:`, `\:`,
		`'`, `\'`,
		`,`, `\,`,
		`[`, `\[`,
		`]`, `\]`,
	)
	return replacer.Replace(s)
}
