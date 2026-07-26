package videolib

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

import _ "embed"

//go:embed spec/video-spec.v1.schema.yaml
var schemaYAML []byte

var (
	compiledSchema     *jsonschema.Schema
	compiledSchemaErr  error
	compiledSchemaOnce sync.Once
)

// ValidateOptions controls semantic validation.
type ValidateOptions struct {
	Timeline string
}

// Validate runs JSON Schema and semantic validation.
func Validate(spec *Spec, opts ValidateOptions) Diagnostics {
	if spec == nil {
		return Diagnostics{errorDiagnostic("", "spec is nil")}
	}

	var diags Diagnostics
	diags = append(diags, validateSchema(spec)...)
	diags = append(diags, validateSemantics(spec, opts)...)
	return diags
}

func validateSchema(spec *Spec) Diagnostics {
	schema, err := getCompiledSchema()
	if err != nil {
		return Diagnostics{errorDiagnostic("", fmt.Sprintf("compile schema: %v", err))}
	}
	if err := schema.Validate(spec.raw); err != nil {
		return diagnosticsFromSchemaError(spec, err)
	}
	return nil
}

func getCompiledSchema() (*jsonschema.Schema, error) {
	compiledSchemaOnce.Do(func() {
		var doc any
		if err := yaml.Unmarshal(schemaYAML, &doc); err != nil {
			compiledSchemaErr = err
			return
		}
		compiler := jsonschema.NewCompiler()
		compiler.DefaultDraft(jsonschema.Draft2020)
		if err := compiler.AddResource("video-spec.v1.schema.yaml", doc); err != nil {
			compiledSchemaErr = err
			return
		}
		compiledSchema, compiledSchemaErr = compiler.Compile("video-spec.v1.schema.yaml")
	})
	return compiledSchema, compiledSchemaErr
}

func diagnosticsFromSchemaError(spec *Spec, err error) Diagnostics {
	var validationErr *jsonschema.ValidationError
	if !errors.As(err, &validationErr) {
		return Diagnostics{errorDiagnostic("", err.Error())}
	}
	out := validationErr.BasicOutput()
	if len(out.Errors) == 0 {
		return Diagnostics{schemaDiagnostic(spec, out.InstanceLocation, out.Error)}
	}
	diags := make(Diagnostics, 0, len(out.Errors))
	for _, unit := range out.Errors {
		diags = append(diags, schemaDiagnostic(spec, unit.InstanceLocation, unit.Error))
	}
	return diags
}

func schemaDiagnostic(spec *Spec, path string, outputErr *jsonschema.OutputError) Diagnostic {
	message := "schema validation failed"
	if outputErr != nil {
		message = outputErr.String()
	}
	diag := errorDiagnostic(path, message)
	pos := spec.sourcePosition(path)
	diag.Line = pos.Line
	diag.Column = pos.Column
	return diag
}

func validateSemantics(spec *Spec, opts ValidateOptions) Diagnostics {
	var diags Diagnostics

	if spec.Version != "" && spec.Version != Version {
		diags = appendAt(spec, diags, "/version", fmt.Sprintf("unsupported version %q", spec.Version))
	}

	assets := map[string]Asset{}
	for i, asset := range spec.Assets {
		path := fmt.Sprintf("/assets/%d", i)
		if asset.Label == "" {
			continue
		}
		if prev, ok := assets[asset.Label]; ok {
			_ = prev
			diags = appendAt(spec, diags, path+"/label", fmt.Sprintf("duplicate asset label %q", asset.Label))
			continue
		}
		assets[asset.Label] = asset
	}

	scenes := map[string]Scene{}
	for i, scene := range spec.Scenes {
		path := fmt.Sprintf("/scenes/%d", i)
		if scene.Label != "" {
			if _, ok := scenes[scene.Label]; ok {
				diags = appendAt(spec, diags, path+"/label", fmt.Sprintf("duplicate scene label %q", scene.Label))
			} else {
				scenes[scene.Label] = scene
			}
		}
		diags = append(diags, validateSceneSemantics(spec, path, scene, assets)...)
	}

	for name, transition := range spec.Transitions {
		path := "/transitions/" + escapeJSONPointer(name)
		if transition.Type != "" && transition.Type != "xfade" {
			diags = appendAt(spec, diags, path+"/type", fmt.Sprintf("unsupported transition type %q", transition.Type))
		}
		if transition.Duration != "" {
			if d, err := ParseDuration(transition.Duration); err != nil {
				diags = appendAt(spec, diags, path+"/duration", err.Error())
			} else if d <= 0 {
				diags = appendAt(spec, diags, path+"/duration", "transition duration must be positive")
			}
		}
	}

	timelineName := opts.Timeline
	if timelineName == "" {
		timelineName = "main"
	}
	if len(spec.Timeline) > 0 {
		items, ok := spec.Timeline[timelineName]
		if !ok {
			diags = appendAt(spec, diags, "/timeline", fmt.Sprintf("timeline %q does not exist", timelineName))
		} else {
			diags = append(diags, validateTimeline(spec, timelineName, items, scenes)...)
		}
	}

	audioLabels := map[string]struct{}{}
	for i, track := range spec.AudioTracks {
		path := fmt.Sprintf("/audioTracks/%d", i)
		if track.Label != "" {
			if _, ok := audioLabels[track.Label]; ok {
				diags = appendAt(spec, diags, path+"/label", fmt.Sprintf("duplicate audio track label %q", track.Label))
			}
			audioLabels[track.Label] = struct{}{}
		}
		asset, ok := assets[track.Asset]
		if track.Asset != "" && !ok {
			diags = appendAt(spec, diags, path+"/asset", fmt.Sprintf("unknown asset %q", track.Asset))
		}
		if ok {
			t := assetType(asset)
			if t != "audio" && t != "video" {
				diags = appendAt(spec, diags, path+"/asset", fmt.Sprintf("audio track asset %q must be audio or video, got %s", track.Asset, t))
			}
		}
		diags = append(diags, validateSourceTimes(spec, path, track.From, track.To, track.Duration)...)
		diags = append(diags, validateAudioEffects(spec, path+"/effects", track.Effects)...)
	}

	return diags
}

func validateSceneSemantics(spec *Spec, path string, scene Scene, assets map[string]Asset) Diagnostics {
	var diags Diagnostics
	switch scene.Type {
	case "video":
		asset, ok := assets[scene.Asset]
		if scene.Asset != "" && !ok {
			diags = appendAt(spec, diags, path+"/asset", fmt.Sprintf("unknown asset %q", scene.Asset))
		}
		if ok && assetType(asset) != "video" {
			diags = appendAt(spec, diags, path+"/asset", fmt.Sprintf("video scene asset %q must be video, got %s", scene.Asset, assetType(asset)))
		}
		diags = append(diags, validateSourceTimes(spec, path, scene.From, scene.To, scene.Duration)...)
	case "image":
		asset, ok := assets[scene.Asset]
		if scene.Asset != "" && !ok {
			diags = appendAt(spec, diags, path+"/asset", fmt.Sprintf("unknown asset %q", scene.Asset))
		}
		if ok && assetType(asset) != "image" {
			diags = appendAt(spec, diags, path+"/asset", fmt.Sprintf("image scene asset %q must be image, got %s", scene.Asset, assetType(asset)))
		}
		if scene.Duration != "" {
			diags = append(diags, validateDurationField(spec, path+"/duration", scene.Duration)...)
		}
	case "color":
		if scene.Duration != "" {
			diags = append(diags, validateDurationField(spec, path+"/duration", scene.Duration)...)
		}
	case "transition":
		if scene.Transition != "" {
			if _, ok := spec.Transitions[scene.Transition]; !ok {
				diags = appendAt(spec, diags, path+"/transition", fmt.Sprintf("unknown transition %q", scene.Transition))
			}
		}
		for i, effect := range scene.Effects {
			effectPath := fmt.Sprintf("%s/effects/%d", path, i)
			if effect.Type != "" && effect.Type != "xfade" {
				diags = appendAt(spec, diags, effectPath+"/type", fmt.Sprintf("transition scene effect %q is not a transition", effect.Type))
			}
			if effect.Duration != "" {
				diags = append(diags, validateDurationField(spec, effectPath+"/duration", effect.Duration)...)
			}
		}
		return diags
	}

	for i, effect := range scene.Effects {
		effectPath := fmt.Sprintf("%s/effects/%d", path, i)
		diags = append(diags, validateEffectSemantics(spec, effectPath, effect, assets)...)
	}
	return diags
}

func validateTimeline(spec *Spec, name string, items []TimelineItem, scenes map[string]Scene) Diagnostics {
	var diags Diagnostics
	for i, item := range items {
		path := fmt.Sprintf("/timeline/%s/%d", escapeJSONPointer(name), i)
		if item.Scene != "" {
			scene, ok := scenes[item.Scene]
			if !ok {
				diags = appendAt(spec, diags, path+"/scene", fmt.Sprintf("unknown scene %q", item.Scene))
			} else if scene.Type == "transition" {
				diags = appendAt(spec, diags, path+"/scene", fmt.Sprintf("scene %q is a transition scene; reference it as a transition", item.Scene))
			}
		}
		if item.Transition != "" {
			if _, ok := spec.Transitions[item.Transition]; !ok {
				diags = appendAt(spec, diags, path+"/transition", fmt.Sprintf("unknown transition %q", item.Transition))
			}
		}
	}
	return diags
}

func validateEffectSemantics(spec *Spec, path string, effect Effect, assets map[string]Asset) Diagnostics {
	var diags Diagnostics
	switch effect.Type {
	case "fadein", "fadeout", "crossfadein", "crossfadeout":
		if effect.Duration != "" {
			diags = append(diags, validateDurationField(spec, path+"/duration", effect.Duration)...)
		}
	case "volume":
		if effect.Level == nil {
			diags = appendAt(spec, diags, path+"/level", "volume effect requires level")
		}
		if effect.Start != "" {
			diags = append(diags, validateDurationField(spec, path+"/start", effect.Start)...)
		}
		if effect.Duration != "" {
			diags = append(diags, validateDurationField(spec, path+"/duration", effect.Duration)...)
		}
	case "overlay":
		asset, ok := assets[effect.Asset]
		if effect.Asset != "" && !ok {
			diags = appendAt(spec, diags, path+"/asset", fmt.Sprintf("unknown asset %q", effect.Asset))
		}
		if ok {
			t := assetType(asset)
			if t != "image" && t != "video" {
				diags = appendAt(spec, diags, path+"/asset", fmt.Sprintf("overlay asset %q must be image or video, got %s", effect.Asset, t))
			}
		}
		if effect.Start != "" {
			diags = append(diags, validateDurationField(spec, path+"/start", effect.Start)...)
		}
		if effect.Duration != "" {
			diags = append(diags, validateDurationField(spec, path+"/duration", effect.Duration)...)
		}
	case "text":
		if effect.Start != "" {
			diags = append(diags, validateDurationField(spec, path+"/start", effect.Start)...)
		}
		if effect.Duration != "" {
			diags = append(diags, validateDurationField(spec, path+"/duration", effect.Duration)...)
		}
	}
	return diags
}

func validateAudioEffects(spec *Spec, basePath string, effects []Effect) Diagnostics {
	var diags Diagnostics
	for i, effect := range effects {
		path := fmt.Sprintf("%s/%d", basePath, i)
		switch effect.Type {
		case "fadein", "fadeout":
			if effect.Duration != "" {
				diags = append(diags, validateDurationField(spec, path+"/duration", effect.Duration)...)
			}
		case "volume":
			if effect.Level == nil {
				diags = appendAt(spec, diags, path+"/level", "volume effect requires level")
			}
			if effect.Start != "" {
				diags = append(diags, validateDurationField(spec, path+"/start", effect.Start)...)
			}
			if effect.Duration != "" {
				diags = append(diags, validateDurationField(spec, path+"/duration", effect.Duration)...)
			}
		}
	}
	return diags
}

func validateSourceTimes(spec *Spec, path, from, to, duration string) Diagnostics {
	var diags Diagnostics
	var fromValue time.Duration
	var toValue time.Duration
	var fromOK bool
	var toOK bool

	if from != "" {
		d, err := ParseSourceTime(from)
		if err != nil {
			diags = appendAt(spec, diags, path+"/from", err.Error())
		} else {
			fromValue = d
			fromOK = true
		}
	}
	if to != "" {
		d, err := ParseSourceTime(to)
		if err != nil {
			diags = appendAt(spec, diags, path+"/to", err.Error())
		} else {
			toValue = d
			toOK = true
		}
	}
	if fromOK && toOK && toValue <= fromValue {
		diags = appendAt(spec, diags, path+"/to", "to must be greater than from")
	}
	if duration != "" {
		diags = append(diags, validateDurationField(spec, path+"/duration", duration)...)
	}
	return diags
}

func validateDurationField(spec *Spec, path, value string) Diagnostics {
	d, err := ParseDuration(value)
	if err != nil {
		return Diagnostics{diagnosticAt(spec, path, err.Error())}
	}
	if d <= 0 {
		return Diagnostics{diagnosticAt(spec, path, "duration must be positive")}
	}
	return nil
}

func appendAt(spec *Spec, diags Diagnostics, path, message string) Diagnostics {
	return append(diags, diagnosticAt(spec, path, message))
}

func diagnosticAt(spec *Spec, path, message string) Diagnostic {
	diag := errorDiagnostic(path, message)
	pos := spec.sourcePosition(path)
	diag.Line = pos.Line
	diag.Column = pos.Column
	return diag
}
