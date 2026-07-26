package videolib

import (
	"context"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestCompileTrimWithFades(t *testing.T) {
	spec, _, err := Decode(strings.NewReader(`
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
    to: "00:05:10"
    effects:
      - type: fadein
        duration: 1s
        applyToAudio: true
      - type: fadeout
        duration: 2s
        applyToAudio: true
`), DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	plan, diags, err := Compile(context.Background(), spec, CompileOptions{OutputPath: "out.mp4"})
	if err != nil {
		t.Fatalf("Compile() error = %v\ndiagnostics:\n%v", err, diags)
	}
	command := ShellCommand(plan.Command)
	for _, want := range []string{
		"trim=start=300:end=310",
		"fade=t=in:st=0:d=1",
		"fade=t=out:st=8:d=2",
		"afade=t=in:st=0:d=1",
		"afade=t=out:st=8:d=2",
		"-map '[scenev0]'",
		"out.mp4",
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("command missing %q:\n%s", want, command)
		}
	}
}

func TestCompileXFadeTimeline(t *testing.T) {
	spec, _, err := Decode(strings.NewReader(`
version: "1.0"
assets:
  - label: vid
    type: video
    path: ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
    from: "00:00:00"
    to: "00:00:10"
  - label: s2
    type: video
    asset: vid
    from: "00:01:00"
    to: "00:01:05"
transitions:
  xfade1:
    type: xfade
    duration: 2s
timeline:
  main:
    - scene: s1
    - transition: xfade1
    - scene: s2
`), DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	plan, diags, err := Compile(context.Background(), spec, CompileOptions{OutputPath: "out.mp4"})
	if err != nil {
		t.Fatalf("Compile() error = %v\ndiagnostics:\n%v", err, diags)
	}
	filterComplex := argAfter(plan.Command.Args, "-filter_complex")
	for _, want := range []string{
		"xfade=transition=fade:duration=2:offset=8",
		"acrossfade=d=2",
	} {
		if !strings.Contains(filterComplex, want) {
			t.Fatalf("filter_complex missing %q:\n%s", want, filterComplex)
		}
	}
}

func TestShellCommandQuoting(t *testing.T) {
	got := ShellCommand(Command{Path: "ffmpeg", Args: []string{"-i", "./has space's.mp4"}})
	want := "ffmpeg -i './has space'\\''s.mp4'"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("ShellCommand() mismatch (-want +got):\n%s", diff)
	}
}

func argAfter(args []string, flag string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}
