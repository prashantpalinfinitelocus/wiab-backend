package domain

import "strings"

// LogSafe strips line breaks from a value that came from a caller before it goes into a log line, so a crafted
// header, path or message cannot forge extra log entries. Values are otherwise kept as they are.
func LogSafe(s string) string {
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}
