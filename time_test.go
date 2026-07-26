package videolib

import (
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	got, err := ParseDuration("1m5s")
	if err != nil {
		t.Fatal(err)
	}
	if got != 65*time.Second {
		t.Fatalf("ParseDuration() = %s, want 1m5s", got)
	}
}

func TestParseSourceTimecode(t *testing.T) {
	got, err := ParseSourceTime("00:05:03.500")
	if err != nil {
		t.Fatal(err)
	}
	want := 5*time.Minute + 3500*time.Millisecond
	if got != want {
		t.Fatalf("ParseSourceTime() = %s, want %s", got, want)
	}
}
