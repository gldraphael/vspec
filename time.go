package videolib

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParseDuration parses video-spec duration syntax.
func ParseDuration(s string) (time.Duration, error) {
	if s == "" {
		return 0, fmt.Errorf("empty duration")
	}
	return time.ParseDuration(s)
}

// ParseSourceTime parses either compact duration syntax or HH:MM:SS.mmm.
func ParseSourceTime(s string) (time.Duration, error) {
	if strings.Contains(s, ":") {
		return parseTimecode(s)
	}
	return ParseDuration(s)
}

func parseTimecode(s string) (time.Duration, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("invalid timecode %q", s)
	}
	hours, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, fmt.Errorf("invalid timecode hours %q", parts[0])
	}
	mins, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, fmt.Errorf("invalid timecode minutes %q", parts[1])
	}
	secs, err := strconv.ParseFloat(parts[2], 64)
	if err != nil {
		return 0, fmt.Errorf("invalid timecode seconds %q", parts[2])
	}
	if mins < 0 || mins > 59 || secs < 0 || secs >= 60 {
		return 0, fmt.Errorf("invalid timecode %q", s)
	}
	total := float64(hours*3600+mins*60) + secs
	return secondsToDuration(total), nil
}

func secondsToDuration(seconds float64) time.Duration {
	return time.Duration(seconds * float64(time.Second))
}

func ffSeconds(d time.Duration) string {
	seconds := d.Seconds()
	s := strconv.FormatFloat(seconds, 'f', 3, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}
