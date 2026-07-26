package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	videolib "github.com/gldraphael/video-spec"
	"github.com/spf13/cobra"
)

func main() {
	if err := newRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type globalFlags struct {
	timeline  string
	ffmpeg    string
	ffprobe   string
	probe     bool
	output    string
	format    string
	container string
	stdout    bool
}

func newRootCommand() *cobra.Command {
	flags := &globalFlags{}
	root := &cobra.Command{
		Use:   "videocli",
		Short: "Compile and render video-spec YAML files",
	}

	root.AddCommand(newValidateCommand(flags))
	root.AddCommand(newCompileCommand(flags))
	root.AddCommand(newRenderCommand(flags))
	root.AddCommand(newPlayCommand(flags))
	return root
}

func newValidateCommand(flags *globalFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate [file]",
		Short: "Validate a video-spec document",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec, diags, err := readSpec(args)
			if err != nil {
				if len(diags) > 0 {
					_ = diags.WriteTo(cmd.ErrOrStderr())
				}
				return err
			}
			diags = videolib.Validate(spec, videolib.ValidateOptions{Timeline: flags.timeline})
			if len(diags) > 0 {
				_ = diags.WriteTo(cmd.ErrOrStderr())
			}
			if diags.HasErrors() {
				return fmt.Errorf("validation failed")
			}
			fmt.Fprintln(cmd.OutOrStdout(), "ok")
			return nil
		},
	}
	cmd.Flags().StringVar(&flags.timeline, "timeline", "", "timeline to validate when timeline is present")
	return cmd
}

func newCompileCommand(flags *globalFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "compile [file]",
		Short: "Print an FFmpeg command for a video-spec document",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec, diags, err := readSpec(args)
			if err != nil {
				if len(diags) > 0 {
					_ = diags.WriteTo(cmd.ErrOrStderr())
				}
				return err
			}
			plan, diags, err := videolib.Compile(cmd.Context(), spec, videolib.CompileOptions{
				Timeline:   flags.timeline,
				OutputPath: flags.output,
				FFmpegPath: flags.ffmpeg,
				Probe:      probeProvider(flags.probe, flags.ffprobe),
			})
			if len(diags) > 0 {
				_ = diags.WriteTo(cmd.ErrOrStderr())
			}
			if err != nil {
				return err
			}
			switch flags.format {
			case "shell":
				fmt.Fprintln(cmd.OutOrStdout(), videolib.ShellCommand(plan.Command))
			case "json":
				data, err := json.MarshalIndent(plan.Command, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), string(data))
			default:
				return fmt.Errorf("unsupported format %q", flags.format)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&flags.output, "output", "o", "", "output media path used in the generated FFmpeg command")
	cmd.Flags().StringVar(&flags.timeline, "timeline", "", "timeline to compile")
	cmd.Flags().StringVar(&flags.format, "format", "shell", "output format: shell or json")
	cmd.Flags().StringVar(&flags.ffmpeg, "ffmpeg", "ffmpeg", "ffmpeg binary path")
	cmd.Flags().StringVar(&flags.ffprobe, "ffprobe", "ffprobe", "ffprobe binary path")
	cmd.Flags().BoolVar(&flags.probe, "probe", false, "probe assets with ffprobe while compiling")
	return cmd
}

func newRenderCommand(flags *globalFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "render [file]",
		Short: "Render a video-spec document with FFmpeg",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if flags.output == "" && !flags.stdout {
				return fmt.Errorf("render requires -o/--output unless --stdout is set")
			}
			spec, diags, err := readSpec(args)
			if err != nil {
				if len(diags) > 0 {
					_ = diags.WriteTo(cmd.ErrOrStderr())
				}
				return err
			}
			outputPath := flags.output
			if flags.stdout {
				outputPath = "-"
				ensureOutputFormat(spec, flags.container)
			}
			plan, diags, err := videolib.Compile(cmd.Context(), spec, videolib.CompileOptions{
				Timeline:   flags.timeline,
				OutputPath: outputPath,
				FFmpegPath: flags.ffmpeg,
				Probe:      probeProvider(flags.probe, flags.ffprobe),
			})
			if len(diags) > 0 {
				_ = diags.WriteTo(cmd.ErrOrStderr())
			}
			if err != nil {
				return err
			}
			return videolib.Run(cmd.Context(), plan.Command, videolib.RunOptions{
				Stdout: cmd.OutOrStdout(),
				Stderr: cmd.ErrOrStderr(),
			})
		},
	}
	cmd.Flags().StringVarP(&flags.output, "output", "o", "", "output media path")
	cmd.Flags().StringVar(&flags.timeline, "timeline", "", "timeline to render")
	cmd.Flags().StringVar(&flags.ffmpeg, "ffmpeg", "ffmpeg", "ffmpeg binary path")
	cmd.Flags().StringVar(&flags.ffprobe, "ffprobe", "ffprobe", "ffprobe binary path")
	cmd.Flags().BoolVar(&flags.probe, "probe", true, "probe assets with ffprobe before rendering")
	cmd.Flags().BoolVar(&flags.stdout, "stdout", false, "write rendered media to stdout")
	cmd.Flags().StringVar(&flags.container, "container", "matroska", "container format when --stdout is set")
	return cmd
}

func newPlayCommand(flags *globalFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "play [file]",
		Short: "Render a video-spec document to ffplay",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec, diags, err := readSpec(args)
			if err != nil {
				if len(diags) > 0 {
					_ = diags.WriteTo(cmd.ErrOrStderr())
				}
				return err
			}
			ensureOutputFormat(spec, flags.container)
			plan, diags, err := videolib.Compile(cmd.Context(), spec, videolib.CompileOptions{
				Timeline:   flags.timeline,
				OutputPath: "-",
				FFmpegPath: flags.ffmpeg,
				Probe:      probeProvider(flags.probe, flags.ffprobe),
			})
			if len(diags) > 0 {
				_ = diags.WriteTo(cmd.ErrOrStderr())
			}
			if err != nil {
				return err
			}
			return videolib.Play(cmd.Context(), plan.Command, flags.output, cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringVar(&flags.timeline, "timeline", "", "timeline to play")
	cmd.Flags().StringVar(&flags.ffmpeg, "ffmpeg", "ffmpeg", "ffmpeg binary path")
	cmd.Flags().StringVar(&flags.ffprobe, "ffprobe", "ffprobe", "ffprobe binary path")
	cmd.Flags().BoolVar(&flags.probe, "probe", true, "probe assets with ffprobe before playing")
	cmd.Flags().StringVar(&flags.output, "ffplay", "ffplay", "ffplay binary path")
	cmd.Flags().StringVar(&flags.container, "container", "matroska", "container format sent to ffplay")
	return cmd
}

func readSpec(args []string) (*videolib.Spec, videolib.Diagnostics, error) {
	filename := "-"
	var r io.Reader = os.Stdin
	if len(args) > 0 && args[0] != "-" {
		filename = args[0]
		file, err := os.Open(args[0])
		if err != nil {
			return nil, nil, err
		}
		defer file.Close()
		r = file
	}
	return videolib.Decode(r, videolib.DecodeOptions{Filename: filename})
}

func probeProvider(enabled bool, path string) videolib.ProbeProvider {
	if !enabled {
		return nil
	}
	return videolib.FFProbeProvider{Path: path}
}

func ensureOutputFormat(spec *videolib.Spec, format string) {
	if format == "" {
		format = "matroska"
	}
	if spec.Output == nil {
		spec.Output = &videolib.Output{}
	}
	spec.Output.Format = format
}

func init() {
	cobra.EnableCommandSorting = false
	cobra.OnInitialize(func() {
		_ = context.Background()
	})
}
