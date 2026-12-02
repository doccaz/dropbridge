package main

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// Set at build time: -ldflags "-X main.version=v1.2.3". A plain `go build` reports "dev" and takes the
// commit from the build information the Go toolchain embeds.
var version = "dev"

const (
	projectURL = "https://github.com/doccaz/dropbridge"
	licenseID  = "Apache-2.0"
)

func shortCommit(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// buildInfo returns the commit and time the Go toolchain recorded, when it did.
func buildInfo() (commit, built string) {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "", ""
	}
	dirty := false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			commit = shortCommit(s.Value)
		case "vcs.time":
			built = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if commit != "" && dirty {
		commit += "-dirty"
	}
	return commit, built
}

func versionText(v, commit, built string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "dropbridge %s", v)
	var parts []string
	if commit != "" {
		parts = append(parts, "commit "+commit)
	}
	if built != "" {
		parts = append(parts, "built "+built)
	}
	if len(parts) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(parts, ", "))
	}
	fmt.Fprintf(&b, "\n%s\nLicensed under the %s license. Please keep the LICENSE and NOTICE files when you redistribute it.\n", projectURL, licenseID)
	return b.String()
}
