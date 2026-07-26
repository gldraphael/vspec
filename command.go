package videolib

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Command is an executable program with argv.
type Command struct {
	Path string   `json:"path"`
	Args []string `json:"args"`
}

// Plan is the concrete FFmpeg command and metadata derived from a spec.
type Plan struct {
	Command  Command        `json:"command"`
	Settings RenderSettings `json:"settings"`
}

// RunOptions controls process execution.
type RunOptions struct {
	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader
}

// Run executes a command without a shell.
func Run(ctx context.Context, command Command, opts RunOptions) error {
	cmd := exec.CommandContext(ctx, command.Path, command.Args...)
	if opts.Stdout != nil {
		cmd.Stdout = opts.Stdout
	}
	if opts.Stderr != nil {
		cmd.Stderr = opts.Stderr
	}
	if opts.Stdin != nil {
		cmd.Stdin = opts.Stdin
	}
	return cmd.Run()
}

// ShellCommand returns a POSIX-shell display form of the command.
func ShellCommand(command Command) string {
	parts := make([]string, 0, len(command.Args)+1)
	parts = append(parts, shellQuote(command.Path))
	for _, arg := range command.Args {
		parts = append(parts, shellQuote(arg))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case strings.ContainsRune("_@%+=:,./-", r):
		default:
			safe = false
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// ProbeProvider provides media metadata used when exact durations or streams
// cannot be inferred from the spec alone.
type ProbeProvider interface {
	Probe(ctx context.Context, path string) (MediaInfo, error)
}

// MediaInfo is the subset of ffprobe metadata needed by the compiler.
type MediaInfo struct {
	Duration    time.Duration `json:"duration,omitempty"`
	HasDuration bool          `json:"hasDuration"`
	HasAudio    bool          `json:"hasAudio"`
	HasVideo    bool          `json:"hasVideo"`
}

// FFProbeProvider invokes the ffprobe binary.
type FFProbeProvider struct {
	Path string
}

// Probe returns metadata for one media path.
func (p FFProbeProvider) Probe(ctx context.Context, path string) (MediaInfo, error) {
	probePath := p.Path
	if probePath == "" {
		probePath = "ffprobe"
	}
	cmd := exec.CommandContext(ctx, probePath,
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return MediaInfo{}, err
	}
	var payload struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return MediaInfo{}, err
	}
	var info MediaInfo
	for _, stream := range payload.Streams {
		switch stream.CodecType {
		case "audio":
			info.HasAudio = true
		case "video":
			info.HasVideo = true
		}
	}
	if payload.Format.Duration != "" {
		seconds, err := strconv.ParseFloat(payload.Format.Duration, 64)
		if err == nil && seconds > 0 {
			info.Duration = secondsToDuration(seconds)
			info.HasDuration = true
		}
	}
	return info, nil
}

// Play pipes an FFmpeg stdout render into ffplay.
func Play(ctx context.Context, ffmpeg Command, ffplayPath string, stderr io.Writer) error {
	if ffplayPath == "" {
		ffplayPath = "ffplay"
	}
	ffmpegCmd := exec.CommandContext(ctx, ffmpeg.Path, ffmpeg.Args...)
	ffmpegOut, err := ffmpegCmd.StdoutPipe()
	if err != nil {
		return err
	}
	ffmpegCmd.Stderr = stderr

	ffplayCmd := exec.CommandContext(ctx, ffplayPath, "-autoexit", "-")
	ffplayCmd.Stdin = ffmpegOut
	ffplayCmd.Stdout = os.Stdout
	ffplayCmd.Stderr = stderr

	if err := ffmpegCmd.Start(); err != nil {
		return err
	}
	if err := ffplayCmd.Start(); err != nil {
		_ = ffmpegCmd.Wait()
		return err
	}
	playErr := ffplayCmd.Wait()
	renderErr := ffmpegCmd.Wait()
	if renderErr != nil {
		return fmt.Errorf("ffmpeg: %w", renderErr)
	}
	if playErr != nil {
		return fmt.Errorf("ffplay: %w", playErr)
	}
	return nil
}
