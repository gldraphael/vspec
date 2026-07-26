package videolib

import (
	"strings"
	"testing"
)

func TestDecodeAndValidateMinimalSpec(t *testing.T) {
	spec, diags, err := Decode(strings.NewReader(`
version: "1.0"
assets:
  - label: vid
    path: ./vid.mp4
scenes:
  - label: s1
    type: video
    asset: vid
`), DecodeOptions{Filename: "test.vspec"})
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("Decode() diagnostics = %v", diags)
	}
	diags = Validate(spec, ValidateOptions{})
	if diags.HasErrors() {
		t.Fatalf("Validate() diagnostics:\n%v", diags)
	}
}

func TestValidateUnknownAssetReference(t *testing.T) {
	spec, _, err := Decode(strings.NewReader(`
version: "1.0"
assets: []
scenes:
  - label: s1
    type: video
    asset: missing
`), DecodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	diags := Validate(spec, ValidateOptions{})
	if !diags.HasErrors() {
		t.Fatal("Validate() succeeded, want unknown asset error")
	}
	if got := diags[len(diags)-1].Path; got != "/scenes/0/asset" {
		t.Fatalf("last diagnostic path = %q, want /scenes/0/asset", got)
	}
}
