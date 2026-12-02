package server

import (
	"bufio"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Network file systems are mounted by the operating system (or the container runtime), never by dropbridge: it
// shares any folder under its parent, and a mounted NFS or SMB export is just another folder. This file reads what
// is mounted so the admin can show which shared folders live on the network, and the web side generates the
// snippets that do the mounting.

// Mount is one mounted file system.
type Mount struct {
	MountPoint string   `json:"mountPoint"`
	Type       string   `json:"type"`   // nfs4, cifs, ext4, ...
	Kind       string   `json:"kind"`   // "nfs", "smb", "other" (another network or remote file system), or "" (local)
	Source     string   `json:"source"` // nas.example:/export, //server/share, /dev/sda1
	Options    []string `json:"options"`
	ReadOnly   bool     `json:"readOnly"`
}

// MountSource lists the mounts; it is replaceable in tests and absent on systems without /proc.
type MountSource func() ([]Mount, error)

// networkKind classifies a file system type: "nfs", "smb", "other" for the remote or network kinds, "" for local ones.
func networkKind(fstype string) string {
	switch fstype {
	case "nfs", "nfs4":
		return "nfs"
	case "cifs", "smb3", "smbfs":
		return "smb"
	case "9p", "ceph", "glusterfs", "davfs", "afs", "ncpfs", "lustre", "beegfs", "orangefs":
		return "other"
	}
	for _, p := range []string{"fuse.sshfs", "fuse.rclone", "fuse.s3fs", "fuse.gcsfuse", "fuse.glusterfs", "fuse.davfs2", "fuse.curlftpfs", "fuse.smbnetfs", "fuse.cephfs"} {
		if fstype == p {
			return "other"
		}
	}
	return ""
}

// unescape undoes the octal escapes /proc/self/mountinfo uses for spaces and other awkward bytes ("\040").
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// safeOption reports whether a mount option is worth showing: behaviour and permissions, never who connected
// or from where (user names, domains, addresses, credentials files).
func safeOption(o string) bool {
	key, _, _ := strings.Cut(o, "=")
	switch key {
	case "ro", "rw", "vers", "nfsvers", "hard", "soft", "proto", "sec", "cache", "rsize", "wsize", "timeo", "retrans",
		"nolock", "noperm", "actimeo", "nounix", "serverino", "file_mode", "dir_mode", "uid", "gid", "mapposix", "nosuid", "nodev", "noexec", "relatime", "noatime":
		return true
	}
	return false
}

func safeOptions(super string) []string {
	out := []string{}
	for _, o := range strings.Split(super, ",") {
		if o != "" && safeOption(o) {
			out = append(out, o)
		}
	}
	return out
}

// parseMountInfo reads /proc/self/mountinfo: "id parent maj:min root mountpoint options [optional...] - fstype source superoptions".
func parseMountInfo(r io.Reader) []Mount {
	var out []Mount
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 {
			continue
		}
		dash := -1
		for i := 6; i < len(f); i++ {
			if f[i] == "-" {
				dash = i
				break
			}
		}
		if dash < 0 || len(f) < dash+3 {
			continue
		}
		m := Mount{MountPoint: unescape(f[4]), Type: f[dash+1], Source: unescape(f[dash+2])}
		perMount := strings.Split(f[5], ",")
		super := ""
		if len(f) > dash+3 {
			super = f[dash+3]
		}
		m.ReadOnly = contains(perMount, "ro") || contains(strings.Split(super, ","), "ro")
		m.Kind = networkKind(m.Type)
		if m.Kind != "" {
			m.Options = safeOptions(super)
		}
		out = append(out, m)
	}
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// owningMount finds the mount that holds path: the one with the longest mount point that is a whole-component prefix.
func owningMount(mounts []Mount, path string) (Mount, bool) {
	path = filepath.Clean(path)
	var best Mount
	found := false
	for _, m := range mounts {
		mp := filepath.Clean(m.MountPoint)
		if path == mp || mp == "/" || strings.HasPrefix(path, mp+"/") {
			if !found || len(mp) > len(filepath.Clean(best.MountPoint)) {
				best, found = m, true
			}
		}
	}
	return best, found
}

// ---- the API -----------------------------------------------------------------------------------------------

type netMountView struct {
	Mount
	Inside     bool   `json:"inside"` // under the folder dropbridge may share from
	Path       string `json:"path"`   // relative to that folder, when inside
	TotalBytes int64  `json:"totalBytes"`
	FreeBytes  int64  `json:"freeBytes"`
}

type netShareView struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Path     string     `json:"path"`
	ReadOnly bool       `json:"readOnly"`
	Network  *Mount     `json:"network"` // the network mount this folder is on, or null
	Space    *spaceInfo `json:"space,omitempty"`
}

type spaceInfo struct {
	TotalBytes int64 `json:"totalBytes"`
	FreeBytes  int64 `json:"freeBytes"`
}

func (a *admin) networkShares(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"supported": true, "parent": a.Parent, "mounts": []netMountView{}, "shares": []netShareView{}}
	mounts, err := a.mountList()
	if err != nil {
		out["supported"] = false
		writeJSON(w, http.StatusOK, out)
		return
	}
	parent, _ := filepath.EvalSymlinks(a.Parent)
	if parent == "" {
		parent = a.Parent
	}
	views := []netMountView{}
	for _, m := range mounts {
		if m.Kind == "" {
			continue
		}
		v := netMountView{Mount: m}
		v.TotalBytes, v.FreeBytes = a.spaceOf(m.MountPoint)
		if rel, err := filepath.Rel(parent, m.MountPoint); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			v.Inside = true
			if rel != "." {
				v.Path = rel
			}
		}
		views = append(views, v)
	}
	out["mounts"] = views
	roots, err := a.Store.ListRoots()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	shares := []netShareView{}
	for _, ro := range roots {
		sv := netShareView{ID: ro.ID, Name: ro.Name, Path: ro.Path, ReadOnly: ro.ReadOnly}
		real, _ := filepath.EvalSymlinks(ro.Path)
		if real == "" {
			real = ro.Path
		}
		if m, ok := owningMount(mounts, real); ok && m.Kind != "" {
			mm := m
			sv.Network = &mm
		}
		if t, f := a.spaceOf(ro.Path); t > 0 {
			sv.Space = &spaceInfo{t, f}
		}
		shares = append(shares, sv)
	}
	out["shares"] = shares
	writeJSON(w, http.StatusOK, out)
}

func (a *admin) mountList() ([]Mount, error) {
	if a.Mounts != nil {
		return a.Mounts()
	}
	return readMounts()
}

func (a *admin) spaceOf(path string) (int64, int64) {
	if a.Space != nil {
		return a.Space(path)
	}
	// a dropped network mount can block statfs indefinitely: ask through the bounded, cached probe
	if _, free, ok := adminSpace(path); ok {
		total, _, _ := adminSpace(path)
		return total, free
	}
	return 0, 0
}

var adminSpace = newSpaceProbe(diskSpaceErr, 3*time.Second, 5*time.Second, time.Now)
