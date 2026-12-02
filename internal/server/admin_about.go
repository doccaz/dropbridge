package server

import (
	"net/http"
	"runtime"
	"time"

	"github.com/doccaz/dropbridge/internal/about"
)

// AboutInfo is what the build knows about itself; main fills it from the version flag and the build information.
type AboutInfo struct{ Version, Commit, Built string }

func (a *admin) about(w http.ResponseWriter, r *http.Request) {
	v := a.About.Version
	if v == "" {
		v = "dev"
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"name":      about.Name,
		"version":   v,
		"commit":    a.About.Commit,
		"built":     a.About.Built,
		"license":   about.LicenseID,
		"repo":      about.ProjectURL,
		"goVersion": runtime.Version(),
		"os":        runtime.GOOS,
		"arch":      runtime.GOARCH,
		"startedAt": a.startedAt.UTC().Format(time.RFC3339),
	})
}

// licenses serves the licence, the credits and every third-party licence as one plain text document.
func (a *admin) licenses(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(about.Notice + "\n\n" + separator + "\n\n" + about.License + "\n\n" + separator + "\n\n" + about.ThirdParty))
}

const separator = "################################################################################"
