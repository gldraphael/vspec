package videolib

import "time"

const Version = "1.0"

// Spec is the root video-spec v1 document.
type Spec struct {
	Schema      string                    `json:"$schema,omitempty" yaml:"$schema"`
	Version     string                    `json:"version" yaml:"version"`
	Metadata    map[string]any            `json:"metadata,omitempty" yaml:"metadata"`
	Assets      []Asset                   `json:"assets" yaml:"assets"`
	Scenes      []Scene                   `json:"scenes" yaml:"scenes"`
	Transitions map[string]Transition     `json:"transitions,omitempty" yaml:"transitions"`
	Timeline    map[string][]TimelineItem `json:"timeline,omitempty" yaml:"timeline"`
	AudioTracks []AudioTrack              `json:"audioTracks,omitempty" yaml:"audioTracks"`
	Output      *Output                   `json:"output,omitempty" yaml:"output"`

	raw       any
	positions map[string]SourcePosition
	filename  string
}

// SourcePosition stores a YAML source location.
type SourcePosition struct {
	Line   int
	Column int
}

// Asset declares reusable input media.
type Asset struct {
	Label    string         `json:"label" yaml:"label"`
	Type     string         `json:"type,omitempty" yaml:"type"`
	Path     string         `json:"path" yaml:"path"`
	Metadata map[string]any `json:"metadata,omitempty" yaml:"metadata"`
}

// Scene describes one renderable segment.
type Scene struct {
	Label      string   `json:"label" yaml:"label"`
	Type       string   `json:"type" yaml:"type"`
	Asset      string   `json:"asset,omitempty" yaml:"asset"`
	From       string   `json:"from,omitempty" yaml:"from"`
	To         string   `json:"to,omitempty" yaml:"to"`
	Duration   string   `json:"duration,omitempty" yaml:"duration"`
	Speed      *float64 `json:"speed,omitempty" yaml:"speed"`
	Color      string   `json:"color,omitempty" yaml:"color"`
	Transition string   `json:"transition,omitempty" yaml:"transition"`
	Effects    []Effect `json:"effects,omitempty" yaml:"effects"`
}

// Transition describes a reusable timeline transition.
type Transition struct {
	Type         string `json:"type" yaml:"type"`
	Duration     string `json:"duration" yaml:"duration"`
	Style        string `json:"style,omitempty" yaml:"style"`
	ApplyToAudio *bool  `json:"applyToAudio,omitempty" yaml:"applyToAudio"`
}

// Effect describes a scene or audio-track effect.
type Effect struct {
	Type            string   `json:"type" yaml:"type"`
	Duration        string   `json:"duration,omitempty" yaml:"duration"`
	Color           string   `json:"color,omitempty" yaml:"color"`
	ApplyToAudio    *bool    `json:"applyToAudio,omitempty" yaml:"applyToAudio"`
	Level           *float64 `json:"level,omitempty" yaml:"level"`
	Start           string   `json:"start,omitempty" yaml:"start"`
	Curve           string   `json:"curve,omitempty" yaml:"curve"`
	Asset           string   `json:"asset,omitempty" yaml:"asset"`
	Position        any      `json:"position,omitempty" yaml:"position"`
	Width           any      `json:"width,omitempty" yaml:"width"`
	Height          any      `json:"height,omitempty" yaml:"height"`
	Opacity         *float64 `json:"opacity,omitempty" yaml:"opacity"`
	Layer           *int     `json:"layer,omitempty" yaml:"layer"`
	Text            string   `json:"text,omitempty" yaml:"text"`
	Font            string   `json:"font,omitempty" yaml:"font"`
	Size            *int     `json:"size,omitempty" yaml:"size"`
	BackgroundColor string   `json:"backgroundColor,omitempty" yaml:"backgroundColor"`
	Style           string   `json:"style,omitempty" yaml:"style"`
}

// TimelineItem references either a scene or transition.
type TimelineItem struct {
	Scene      string `json:"scene,omitempty" yaml:"scene"`
	Transition string `json:"transition,omitempty" yaml:"transition"`
}

// AudioTrack describes an audio layer mixed over the rendered timeline.
type AudioTrack struct {
	Label    string   `json:"label,omitempty" yaml:"label"`
	Asset    string   `json:"asset" yaml:"asset"`
	From     string   `json:"from,omitempty" yaml:"from"`
	To       string   `json:"to,omitempty" yaml:"to"`
	Start    string   `json:"start,omitempty" yaml:"start"`
	Duration string   `json:"duration,omitempty" yaml:"duration"`
	Volume   *float64 `json:"volume,omitempty" yaml:"volume"`
	Effects  []Effect `json:"effects,omitempty" yaml:"effects"`
}

// Output describes target render settings.
type Output struct {
	Format          string  `json:"format,omitempty" yaml:"format"`
	Width           int     `json:"width,omitempty" yaml:"width"`
	Height          int     `json:"height,omitempty" yaml:"height"`
	FrameRate       float64 `json:"frameRate,omitempty" yaml:"frameRate"`
	BackgroundColor string  `json:"backgroundColor,omitempty" yaml:"backgroundColor"`
	VideoCodec      string  `json:"videoCodec,omitempty" yaml:"videoCodec"`
	AudioCodec      string  `json:"audioCodec,omitempty" yaml:"audioCodec"`
	SampleRate      int     `json:"sampleRate,omitempty" yaml:"sampleRate"`
}

// Defaults controls renderer defaults for omitted output settings.
type Defaults struct {
	Format          string
	Width           int
	Height          int
	FrameRate       float64
	BackgroundColor string
	VideoCodec      string
	AudioCodec      string
	SampleRate      int
}

// DefaultSettings returns stable renderer defaults.
func DefaultSettings() Defaults {
	return Defaults{
		Format:          "mp4",
		Width:           1920,
		Height:          1080,
		FrameRate:       30,
		BackgroundColor: "black",
		SampleRate:      48000,
	}
}

// RenderSettings is the concrete output configuration used by a plan.
type RenderSettings struct {
	Format          string  `json:"format"`
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	FrameRate       float64 `json:"frameRate"`
	BackgroundColor string  `json:"backgroundColor"`
	VideoCodec      string  `json:"videoCodec"`
	AudioCodec      string  `json:"audioCodec"`
	SampleRate      int     `json:"sampleRate"`
}

// DurationValue represents a duration that may require probing media metadata.
type DurationValue struct {
	Value time.Duration
	Known bool
}

func assetType(a Asset) string {
	if a.Type == "" {
		return "video"
	}
	return a.Type
}

func boolDefault(v *bool, fallback bool) bool {
	if v == nil {
		return fallback
	}
	return *v
}

func floatDefault(v *float64, fallback float64) float64 {
	if v == nil {
		return fallback
	}
	return *v
}

func intDefault(v *int, fallback int) int {
	if v == nil {
		return fallback
	}
	return *v
}
