// Package about holds what the program says about itself: its name, where the original project lives, its
// licence, and the licence texts of everything inside it, embedded so a binary carries them wherever it goes.
package about

import _ "embed"

const (
	Name       = "dropbridge"
	ProjectURL = "https://github.com/doccaz/dropbridge"
	LicenseID  = "Apache-2.0"
)

// The three files are copies of the ones at the repository root (tools/licenses.py refreshes them; a test
// fails if they differ), because go:embed cannot reach outside this directory.
var (
	//go:embed LICENSE
	License string
	//go:embed NOTICE
	Notice string
	//go:embed THIRD_PARTY_LICENSES.txt
	ThirdParty string
)
