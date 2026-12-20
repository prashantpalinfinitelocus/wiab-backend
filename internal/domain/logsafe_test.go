package domain

import "testing"

func TestLogSafeStripsLineBreaks(t *testing.T) {
	got := LogSafe("abc\r\nforged level=ERROR\n")
	if got != "abcforged level=ERROR" {
		t.Fatalf("LogSafe = %q", got)
	}
	if LogSafe("plain-id_1") != "plain-id_1" {
		t.Fatal("a clean value must be unchanged")
	}
}
