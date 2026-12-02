package main

import (
	"strings"
	"testing"
)

func TestVersionTextCreditsTheProject(t *testing.T) {
	got := versionText("v1.2.3", "abc1234", "2026-12-02")
	for _, want := range []string{"dropbridge v1.2.3", "abc1234", "2026-12-02", "https://github.com/doccaz/dropbridge", "Apache-2.0"} {
		if !strings.Contains(got, want) {
			t.Errorf("version text lacks %q:\n%s", want, got)
		}
	}
}

func TestVersionTextWithoutBuildInformation(t *testing.T) {
	got := versionText("dev", "", "")
	if !strings.HasPrefix(got, "dropbridge dev\n") {
		t.Fatalf("a plain `go build` must still print something sensible:\n%s", got)
	}
	if strings.Contains(got, "()") || strings.Contains(got, "built ") {
		t.Fatalf("empty commit or date must not leave placeholders:\n%s", got)
	}
}

func TestShortCommit(t *testing.T) {
	if got := shortCommit("0123456789abcdef0123"); got != "0123456" {
		t.Fatalf("got %q", got)
	}
	if got := shortCommit("abc"); got != "abc" {
		t.Fatalf("got %q", got)
	}
}
