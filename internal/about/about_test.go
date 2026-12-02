package about

import (
	"os"
	"strings"
	"testing"
)

func TestEmbeddedLegalTextMatchesTheRepositoryRoot(t *testing.T) {
	// the files in this directory are copies (go:embed cannot reach the repository root); a copy that drifted
	// would put the wrong licence text into the binary
	for name, got := range map[string]string{"LICENSE": License, "NOTICE": Notice, "THIRD_PARTY_LICENSES.txt": ThirdParty} {
		want, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s: the embedded copy differs from the file at the repository root (run `python3 tools/licenses.py`)", name)
		}
		if len(strings.TrimSpace(got)) < 200 {
			t.Errorf("%s is nearly empty", name)
		}
	}
}

func TestLegalTextIsWhatItSaysItIs(t *testing.T) {
	if !strings.Contains(License, "Apache License") || !strings.Contains(License, "Version 2.0") {
		t.Error("LICENSE is not the Apache 2.0 text")
	}
	if !strings.Contains(Notice, ProjectURL) {
		t.Errorf("NOTICE must point at the original repository %s", ProjectURL)
	}
	for _, dep := range []string{"modernc.org/sqlite", "golang.org/x/crypto", "svelte"} {
		if !strings.Contains(ThirdParty, dep) {
			t.Errorf("THIRD_PARTY_LICENSES.txt lacks %s", dep)
		}
	}
}
