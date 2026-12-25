package main

import (
	"strings"
	"time"

	"prochub/internal/logging"
)

const (
	systemLogTimeLayout    = "2006-01-02 15:04:05"
	systemLogDefaultWindow = 24 * time.Hour
	systemLogMaxBytes      = 500 * 1024
)

// parseSystemLogTime parses the local "YYYY-MM-DD HH:mm:ss" values sent by the
// feedback page's laydate range picker.
func parseSystemLogTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	parsed, err := time.ParseInLocation(systemLogTimeLayout, value, time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

// resolveSystemLogRange applies the requested local range and falls back to
// the last 24 hours for missing or malformed bounds.
func resolveSystemLogRange(startTime, endTime string, now time.Time) (time.Time, time.Time) {
	end, hasEnd := parseSystemLogTime(endTime)
	if !hasEnd {
		end = now
	}
	start, hasStart := parseSystemLogTime(startTime)
	if !hasStart {
		start = end.Add(-systemLogDefaultWindow)
	}
	return start, end
}

// filterSystemLogContent keeps only lines whose stored timestamp falls inside
// the requested range. Lines without a parseable timestamp are preserved.
func filterSystemLogContent(content string, start, end time.Time) string {
	var out strings.Builder
	for _, line := range strings.Split(content, "\n") {
		if line == "" {
			continue
		}
		entry, ok := logging.ParseLine(line)
		if ok && (entry.Timestamp.Before(start) || entry.Timestamp.After(end)) {
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}
