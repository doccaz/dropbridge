package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/doccaz/dropbridge/internal/files"
	"github.com/doccaz/dropbridge/internal/safefs"
	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/transfer"
)

// Configuration export and import: the shares and the links that still work (and two settings), so that an
// instance can be moved to another host or rebuilt after a mishap, with the links customers already hold still working.
//
// The file with links in it is SENSITIVE: it holds each link's token (its address) and its password hash. The
// export says so and is never cached; the password itself is not in it (only the hash is stored anywhere). The import
// is strict and all-or-nothing: the whole file is checked first and a single problem refuses all of it, nothing
// that already exists is overwritten, counters start from nothing, and what it reports never repeats a token or a hash.

const (
	configKind        = "config"
	configVersion     = 1
	maxConfigBytes    = 2 << 20
	maxConfigRoots    = 1000
	maxConfigLinks    = 10000
	argon2idPrefix    = "$argon2id$v="
	maxPasswordHashLn = 300
)

type configFile struct {
	Kind       string         `json:"dropbridge"`
	Version    int            `json:"version"`
	ExportedAt string         `json:"exportedAt"`
	Settings   configSettings `json:"settings"`
	Roots      []configRoot   `json:"roots"`
	Links      []configLink   `json:"links"`
}

type configSettings struct {
	PublicURL  string `json:"publicUrl,omitempty"`
	GlobalKbps int64  `json:"globalKbps,omitempty"`
}

type configRoot struct {
	Name     string `json:"name"`
	Path     string `json:"path"` // relative to the parent folder, so it moves with the data
	ReadOnly bool   `json:"readOnly"`
}

type configLink struct {
	Label        string `json:"label"`
	Root         string `json:"root"` // the share's name
	Subpath      string `json:"subpath"`
	Mode         string `json:"mode"`
	Token        string `json:"token"`
	PasswordHash string `json:"passwordHash,omitempty"`
	ExpiresAt    string `json:"expiresAt,omitempty"` // RFC 3339; empty = never
	MaxBytes     int64  `json:"maxBytes"`
	RateKbps     int64  `json:"rateKbps"`
	Message      string `json:"message,omitempty"`
	AllowedTypes string `json:"allowedTypes,omitempty"`
	MaxFileBytes int64  `json:"maxFileBytes"`
	MaxDownloads int64  `json:"maxDownloads"`
}

func (a *admin) configExport(w http.ResponseWriter, r *http.Request) {
	withLinks := r.URL.Query().Get("links") != "0"
	roots, err := a.Store.ListRoots()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	cf := configFile{Kind: configKind, Version: configVersion, ExportedAt: time.Now().UTC().Format(time.RFC3339), Roots: []configRoot{}, Links: []configLink{}}
	names := map[int64]string{}
	for _, ro := range roots {
		rel, err := filepath.Rel(a.Parent, ro.Path)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue // outside the parent folder: cannot be recreated anywhere, so it is not exported
		}
		names[ro.ID] = ro.Name
		cf.Roots = append(cf.Roots, configRoot{Name: ro.Name, Path: filepath.ToSlash(rel), ReadOnly: ro.ReadOnly})
	}
	if v, ok, _ := a.Store.Setting(SettingPublicURL); ok {
		cf.Settings.PublicURL = v
	}
	if v, ok, _ := a.Store.Setting(SettingGlobalKbps); ok {
		cf.Settings.GlobalKbps, _ = strconv.ParseInt(v, 10, 64)
	}
	if withLinks {
		links, err := a.Store.ListLinks()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		now := time.Now()
		for i := len(links) - 1; i >= 0; i-- { // oldest first, so a rebuilt instance lists them in the same order
			l := links[i]
			name, ok := names[l.RootID]
			if !ok || l.State(now) != store.StateActive {
				continue // a revoked or expired link is not configuration to carry over
			}
			cl := configLink{Label: l.Label, Root: name, Subpath: l.Subpath, Mode: string(l.Mode), Token: l.Token, PasswordHash: l.PasswordHash,
				MaxBytes: l.MaxBytes, RateKbps: l.RateKbps, Message: l.Message, AllowedTypes: l.AllowedTypes, MaxFileBytes: l.MaxFileBytes, MaxDownloads: l.MaxDownloads}
			if !l.ExpiresAt.IsZero() {
				cl.ExpiresAt = l.ExpiresAt.UTC().Format(time.RFC3339)
			}
			cf.Links = append(cf.Links, cl)
		}
	}
	detail := "without links"
	if withLinks {
		detail = fmt.Sprintf("%d links, with their addresses and password hashes", len(cf.Links))
	}
	a.audit(r, 0, "config_export", detail, 0)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="dropbridge-config.json"`)
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(cf)
}

type importItem struct {
	Name   string `json:"name,omitempty"`
	Label  string `json:"label,omitempty"`
	Action string `json:"action"` // create | exists | expired
}

type importReport struct {
	DryRun   bool         `json:"dryRun"`
	Roots    []importItem `json:"roots"`
	Links    []importItem `json:"links"`
	Settings struct {
		PublicURL  string `json:"publicUrl"` // set | kept | none
		GlobalKbps string `json:"globalKbps"`
	} `json:"settings"`
	Created struct {
		Roots int `json:"roots"`
		Links int `json:"links"`
	} `json:"created"`
}

var (
	tokenRE = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	hashRE  = regexp.MustCompile(`^\$argon2id\$v=\d+\$m=\d+,t=\d+,p=\d+\$[A-Za-z0-9+/=_-]+\$[A-Za-z0-9+/=_-]+$`)
)

// configImport checks a whole file and then, unless ?dry=1, applies it. Any problem refuses all of it.
func (a *admin) configImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxConfigBytes))
	if err != nil {
		http.Error(w, "the file is too large", http.StatusRequestEntityTooLarge)
		return
	}
	var cf configFile
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cf); err != nil {
		http.Error(w, "this is not a dropbridge configuration file", http.StatusBadRequest)
		return
	}
	if cf.Kind != configKind || cf.Version != configVersion {
		http.Error(w, "this is not a dropbridge configuration file of a version this server reads", http.StatusBadRequest)
		return
	}
	dry := r.URL.Query().Get("dry") == "1"
	rep, plan, problems := a.planImport(cf)
	rep.DryRun = dry
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"problems": problems})
		return
	}
	if !dry {
		if err := a.applyImport(plan, &rep); err != nil {
			http.Error(w, "the import stopped part way: "+err.Error(), http.StatusInternalServerError)
			return
		}
		a.audit(r, 0, "config_import", fmt.Sprintf("%d shares and %d links created", rep.Created.Roots, rep.Created.Links), 0)
	}
	writeJSON(w, http.StatusOK, rep)
}

// plannedLink is a link to create and the name of the share it goes on (a share made by this same import has no id yet).
type plannedLink struct {
	root string
	link store.NewLink
}

type importPlan struct {
	roots    []configRoot      // to create, with their absolute path in .Path
	rootPath map[string]string // name -> absolute path, existing and new
	links    []plannedLink     // to create
	url      string            // public address to set ("" = leave)
	kbps     *int64            // global limit to set (nil = leave)
}

func (a *admin) planImport(cf configFile) (importReport, importPlan, []string) {
	var rep importReport
	rep.Roots, rep.Links = []importItem{}, []importItem{}
	plan := importPlan{rootPath: map[string]string{}}
	var problems []string
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	if len(cf.Roots) > maxConfigRoots || len(cf.Links) > maxConfigLinks {
		bad("the file has too many shares or links")
		return rep, plan, problems
	}
	have, err := a.Store.ListRoots()
	if err != nil {
		return rep, plan, []string{"internal error"}
	}
	byName, byPath := map[string]store.Root{}, map[string]store.Root{}
	roReadOnly := map[string]bool{}
	for _, ro := range have {
		byName[ro.Name], byPath[ro.Path] = ro, ro
		plan.rootPath[ro.Name] = ro.Path
		roReadOnly[ro.Name] = ro.ReadOnly
	}
	seen := map[string]bool{}
	for i, cr := range cf.Roots {
		if !nameRE.MatchString(cr.Name) {
			bad("share %d: the name is not valid", i+1)
			continue
		}
		if seen[cr.Name] {
			bad("share %q appears twice", cr.Name)
			continue
		}
		seen[cr.Name] = true
		real, err := safefs.Resolve(a.Parent, cr.Path)
		if err != nil {
			bad("share %q: the path is not allowed here", cr.Name)
			continue
		}
		if st, err := os.Stat(real); err != nil || !st.IsDir() {
			bad("share %q: the folder %q does not exist on this server", cr.Name, cr.Path)
			continue
		}
		if ex, ok := byName[cr.Name]; ok {
			if ex.Path != real {
				bad("share %q already exists and points somewhere else", cr.Name)
				continue
			}
			rep.Roots = append(rep.Roots, importItem{Name: cr.Name, Action: "exists"})
			roReadOnly[cr.Name] = ex.ReadOnly
			continue
		}
		if ex, ok := byPath[real]; ok {
			bad("the folder of share %q is already shared under the name %q", cr.Name, ex.Name)
			continue
		}
		plan.roots = append(plan.roots, configRoot{Name: cr.Name, Path: real, ReadOnly: cr.ReadOnly})
		plan.rootPath[cr.Name] = real
		roReadOnly[cr.Name] = cr.ReadOnly
		rep.Roots = append(rep.Roots, importItem{Name: cr.Name, Action: "create"})
	}
	haveTokens := map[string]bool{}
	if links, err := a.Store.ListLinks(); err == nil {
		for _, l := range links {
			haveTokens[l.Token] = true
		}
	}
	now := time.Now()
	for i, cl := range cf.Links {
		n := i + 1
		label := cl.Label
		path, ok := plan.rootPath[cl.Root]
		switch {
		case !ok:
			bad("link %d: it refers to a share %q that is not in the file or on this server", n, cl.Root)
			continue
		case !tokenRE.MatchString(cl.Token):
			bad("link %d: the address token is not valid", n)
			continue
		case cl.PasswordHash != "" && (len(cl.PasswordHash) > maxPasswordHashLn || !strings.HasPrefix(cl.PasswordHash, argon2idPrefix) || !hashRE.MatchString(cl.PasswordHash)):
			bad("link %d: the password is not stored in a form this server reads", n)
			continue
		case !validImportMode(cl.Mode):
			bad("link %d: the mode must be download, upload or both", n)
			continue
		case roReadOnly[cl.Root] && cl.Mode != string(store.ModeDownload):
			bad("link %d: share %q is read-only, so only download links can be on it", n, cl.Root)
			continue
		case cl.MaxBytes < 0 || cl.MaxBytes > 1<<50 || cl.MaxFileBytes < 0 || cl.MaxFileBytes > maxUploadSize || cl.MaxDownloads < 0 || cl.MaxDownloads > maxDownloadsCap || !transfer.ValidRate(cl.RateKbps):
			bad("link %d: a limit is out of range", n)
			continue
		}
		msg, types, why := checkRules(cl.Message, cl.AllowedTypes, 0)
		if why != "" || len([]rune(label)) > 100 {
			bad("link %d: %s", n, firstNonEmpty(why, "the name is too long"))
			continue
		}
		sub, err := files.CleanRel(cl.Subpath)
		if err != nil {
			bad("link %d: the sub-folder is not valid", n)
			continue
		}
		sp, err := files.Open(path, sub)
		if err != nil {
			bad("link %d: the sub-folder %q does not exist in share %q", n, cl.Subpath, cl.Root)
			continue
		}
		sp.Close()
		var exp time.Time
		if cl.ExpiresAt != "" {
			if exp, err = time.Parse(time.RFC3339, cl.ExpiresAt); err != nil {
				bad("link %d: the end date is not valid", n)
				continue
			}
			if !exp.After(now) {
				rep.Links = append(rep.Links, importItem{Label: label, Action: "expired"})
				continue
			}
		}
		if haveTokens[cl.Token] {
			rep.Links = append(rep.Links, importItem{Label: label, Action: "exists"})
			continue
		}
		haveTokens[cl.Token] = true
		plan.links = append(plan.links, plannedLink{cl.Root, store.NewLink{Token: cl.Token, Label: label, Subpath: sub, Mode: store.Mode(cl.Mode), PasswordHash: cl.PasswordHash,
			ExpiresAt: exp.UTC(), MaxBytes: cl.MaxBytes, RateKbps: cl.RateKbps, Message: msg, AllowedTypes: types, MaxFileBytes: cl.MaxFileBytes, MaxDownloads: cl.MaxDownloads}})
		rep.Links = append(rep.Links, importItem{Label: label, Action: "create"})
	}
	rep.Settings.PublicURL, rep.Settings.GlobalKbps = "none", "none"
	if cf.Settings.PublicURL != "" {
		u, err := NormalizePublicURL(cf.Settings.PublicURL)
		if err != nil {
			bad("the public address is not valid")
		} else if _, ok, _ := a.Store.Setting(SettingPublicURL); ok {
			rep.Settings.PublicURL = "kept"
		} else {
			plan.url, rep.Settings.PublicURL = u, "set"
		}
	}
	if cf.Settings.GlobalKbps != 0 {
		if !transfer.ValidRate(cf.Settings.GlobalKbps) {
			bad("the server-wide speed limit is out of range")
		} else if v, ok, _ := a.Store.Setting(SettingGlobalKbps); ok && v != "0" && v != "" {
			rep.Settings.GlobalKbps = "kept"
		} else {
			k := cf.Settings.GlobalKbps
			plan.kbps, rep.Settings.GlobalKbps = &k, "set"
		}
	}
	return rep, plan, problems
}

func validImportMode(m string) bool {
	return m == string(store.ModeDownload) || m == string(store.ModeUpload) || m == string(store.ModeBoth)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// applyImport makes what planImport checked. The whole file was validated first, so what can still go wrong here is the
// database itself; anything that already exists was left out of the plan.
func (a *admin) applyImport(plan importPlan, rep *importReport) error {
	ids := map[string]int64{}
	have, err := a.Store.ListRoots()
	if err != nil {
		return err
	}
	for _, ro := range have {
		ids[ro.Name] = ro.ID
	}
	for _, cr := range plan.roots {
		ro, err := a.Store.AddRoot(cr.Name, cr.Path, cr.ReadOnly)
		if err != nil {
			return fmt.Errorf("share %q: %w", cr.Name, err)
		}
		ids[cr.Name] = ro.ID
		rep.Created.Roots++
	}
	for _, pl := range plan.links {
		nl := pl.link
		nl.RootID = ids[pl.root]
		if _, err := a.Store.CreateLink(nl); err != nil {
			if errors.Is(err, store.ErrExists) {
				continue // created by someone else a moment ago: it exists, which is the goal
			}
			return fmt.Errorf("link %q: %w", nl.Label, err)
		}
		rep.Created.Links++
	}
	if plan.url != "" {
		if err := a.Store.SetSetting(SettingPublicURL, plan.url); err != nil {
			return err
		}
	}
	if plan.kbps != nil {
		if err := a.Store.SetSetting(SettingGlobalKbps, strconv.FormatInt(*plan.kbps, 10)); err != nil {
			return err
		}
		if a.Throttle != nil {
			a.Throttle.SetGlobal(*plan.kbps)
		}
	}
	return nil
}
