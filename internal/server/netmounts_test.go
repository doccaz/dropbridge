package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleMountInfo = `47 1 0:42 /@/.snapshots/1/snapshot / rw,relatime shared:1 - btrfs /dev/nvme0n1p2 rw,ssd,subvolid=267
52 47 0:50 / /shares rw,relatime - tmpfs tmpfs rw
301 52 0:77 / /shares/nas rw,relatime shared:9 master:3 - nfs4 nas.example:/export/projects rw,vers=4.2,rsize=1048576,wsize=1048576,hard,proto=tcp,timeo=600,retrans=2,sec=sys,clientaddr=10.0.0.5,local_lock=none,addr=10.0.0.1
302 52 0:78 / /shares/Office\040docs rw,relatime - cifs //files.example/Office\040docs rw,vers=3.1.1,cache=strict,username=bob,domain=CORP,uid=65532,gid=65532,addr=10.0.0.9,file_mode=0664,dir_mode=0775,soft,password=hunter2
303 52 0:79 / /shares/nas2 rw,relatime - nfs nas.example:/export/other ro,vers=3
304 47 0:80 / /mnt/ssh rw,nosuid,nodev,relatime - fuse.sshfs bob@host:/data rw,user_id=1000,group_id=100
`

func TestParseMountInfo(t *testing.T) {
	ms := parseMountInfo(strings.NewReader(sampleMountInfo))
	if len(ms) != 6 {
		t.Fatalf("got %d mounts", len(ms))
	}
	by := map[string]Mount{}
	for _, m := range ms {
		by[m.MountPoint] = m
	}
	nas := by["/shares/nas"]
	if nas.Type != "nfs4" || nas.Source != "nas.example:/export/projects" || nas.Kind != "nfs" || nas.ReadOnly {
		t.Fatalf("nfs4: %+v", nas)
	}
	off, ok := by["/shares/Office docs"] // octal escapes in the mount point and the source are undone
	if !ok || off.Source != "//files.example/Office docs" || off.Kind != "smb" {
		t.Fatalf("cifs with a space: %+v (%v)", off, ok)
	}
	if !by["/shares/nas2"].ReadOnly || by["/shares/nas2"].Kind != "nfs" {
		t.Fatalf("nfs read-only: %+v", by["/shares/nas2"])
	}
	if by["/mnt/ssh"].Kind != "other" || by["/"].Kind != "" || by["/shares"].Kind != "" {
		t.Fatalf("kinds: ssh=%q root=%q tmpfs=%q", by["/mnt/ssh"].Kind, by["/"].Kind, by["/shares"].Kind)
	}
}

func TestParseMountInfoIgnoresJunk(t *testing.T) {
	ms := parseMountInfo(strings.NewReader("\n   \nnot a mount line\n1 2 3\n301 52 0:77 / /x rw - nfs4 s:/e rw\n"))
	if len(ms) != 1 || ms[0].MountPoint != "/x" {
		t.Fatalf("%+v", ms)
	}
}

func TestNetworkKinds(t *testing.T) {
	for typ, want := range map[string]string{
		"nfs": "nfs", "nfs4": "nfs", "cifs": "smb", "smb3": "smb", "smbfs": "smb", "fuse.sshfs": "other", "fuse.rclone": "other",
		"9p": "other", "ceph": "other", "glusterfs": "other", "fuse.glusterfs": "other", "davfs": "other",
		"ext4": "", "btrfs": "", "xfs": "", "tmpfs": "", "overlay": "", "vfat": "", "fuse.portal": "", "fuseblk": "", "": "",
	} {
		if got := networkKind(typ); got != want {
			t.Errorf("%q: %q, want %q", typ, got, want)
		}
	}
}

func TestMountOptionsNeverLeakCredentialsOrAddresses(t *testing.T) {
	ms := parseMountInfo(strings.NewReader(sampleMountInfo))
	for _, m := range ms {
		joined := strings.Join(m.Options, ",")
		for _, bad := range []string{"username", "password", "hunter2", "bob", "domain", "CORP", "addr", "10.0.0", "clientaddr", "credentials"} {
			if strings.Contains(joined, bad) {
				t.Errorf("%s: options leak %q: %s", m.MountPoint, bad, joined)
			}
		}
	}
	var smb Mount
	for _, m := range ms {
		if m.Kind == "smb" {
			smb = m
		}
	}
	for _, want := range []string{"vers=3.1.1", "uid=65532", "gid=65532", "soft", "file_mode=0664"} {
		found := false
		for _, o := range smb.Options {
			found = found || o == want
		}
		if !found {
			t.Errorf("a useful option was dropped: %s in %v", want, smb.Options)
		}
	}
}

func TestOwningMountIsTheLongestWholeComponentPrefix(t *testing.T) {
	ms := parseMountInfo(strings.NewReader(sampleMountInfo))
	cases := map[string]string{
		"/shares/nas/projects/x": "/shares/nas",
		"/shares/nas":            "/shares/nas",
		"/shares/nas2/x":         "/shares/nas2",
		"/shares/nas-other":      "/shares", // not /shares/nas: that is not a path boundary
		"/shares/Office docs/a":  "/shares/Office docs",
		"/home/x":                "/",
		"/shares":                "/shares",
	}
	for path, want := range cases {
		m, ok := owningMount(ms, path)
		if !ok || m.MountPoint != want {
			t.Errorf("%s: %q (%v), want %q", path, m.MountPoint, ok, want)
		}
	}
	if _, ok := owningMount(nil, "/x"); ok {
		t.Error("no mounts, no owner")
	}
}

// ---- the API -----------------------------------------------------------------------------------------------

func netEnv(t *testing.T, mounts []Mount, err error) *env {
	t.Helper()
	e := newEnv(t)
	e.admin.Mounts = func() ([]Mount, error) { return mounts, err }
	e.admin.Space = func(path string) (int64, int64) { return 1000, 250 }
	return e
}

func TestNetworkSharesReportWhichSharedFoldersAreOnTheNetwork(t *testing.T) {
	// the test environment's parent holds "up" and "docs"; pretend "docs" is a mounted NFS export
	e := newEnv(t)
	docs := filepath.Join(e.parent, "docs")
	up := addRoot(t, e, "Local", "up", false)
	nfs := addRoot(t, e, "Docs", "docs", true)
	real := func(p string) string { r, _ := filepath.EvalSymlinks(p); return r }
	mounts := []Mount{
		{MountPoint: "/", Type: "ext4", Source: "/dev/sda1"},
		{MountPoint: real(docs), Type: "nfs4", Kind: "nfs", Source: "nas.example:/export/docs", Options: []string{"rw", "vers=4.2"}},
		{MountPoint: "/elsewhere/ssh", Type: "fuse.sshfs", Kind: "other", Source: "bob@host:/data"},
	}
	e.admin.Mounts = func() ([]Mount, error) { return mounts, nil }
	e.admin.Space = func(path string) (int64, int64) { return 1000, 250 }

	w := e.do("GET", "/api/network-shares", "", nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got struct {
		Supported bool
		Parent    string
		Mounts    []struct {
			MountPoint, Type, Kind, Source string
			Inside                         bool
			Path                           string
			TotalBytes, FreeBytes          int64
		}
		Shares []struct {
			ID      int64
			Name    string
			Network *struct{ MountPoint, Type, Kind, Source string }
		}
	}
	json.Unmarshal(w.Body.Bytes(), &got)
	if !got.Supported || got.Parent == "" {
		t.Fatalf("%+v", got)
	}
	// only network mounts are listed; the one under the parent is shareable and has a path relative to it
	if len(got.Mounts) != 2 {
		t.Fatalf("mounts: %+v", got.Mounts)
	}
	var in, out int
	for _, m := range got.Mounts {
		if m.Inside {
			in++
			if m.Path != "docs" || m.Kind != "nfs" || m.TotalBytes != 1000 || m.FreeBytes != 250 {
				t.Errorf("inside: %+v", m)
			}
		} else {
			out++
		}
	}
	if in != 1 || out != 1 {
		t.Fatalf("inside %d outside %d", in, out)
	}
	byName := map[string]bool{}
	for _, s := range got.Shares {
		byName[s.Name] = s.Network != nil
		if s.Name == "Docs" && (s.Network == nil || s.Network.Kind != "nfs" || s.Network.Source != "nas.example:/export/docs") {
			t.Errorf("Docs should be on nfs: %+v", s.Network)
		}
	}
	if byName["Local"] || !byName["Docs"] {
		t.Fatalf("which shares are on the network: %v", byName)
	}
	_ = up
	_ = nfs
}

func TestNetworkSharesWhenTheSystemCannotSay(t *testing.T) {
	e := netEnv(t, nil, errors.New("unsupported"))
	var got struct {
		Supported bool
		Mounts    []any
		Shares    []any
	}
	w := e.do("GET", "/api/network-shares", "", nil)
	json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 200 || got.Supported || got.Mounts == nil || got.Shares == nil {
		t.Fatalf("it must answer, and say it cannot tell, with empty lists rather than null: %d %s", w.Code, w.Body)
	}
}

func TestNetworkSharesNeedTheAdminToken(t *testing.T) {
	e := netEnv(t, nil, nil)
	if w := e.do("GET", "/api/network-shares", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("%d", w.Code)
	}
}

func TestRealMountInfoParses(t *testing.T) {
	if _, err := os.Stat("/proc/self/mountinfo"); err != nil {
		t.Skip("no /proc")
	}
	ms, err := readMounts()
	if err != nil || len(ms) == 0 {
		t.Fatalf("%v %d", err, len(ms))
	}
	if _, ok := owningMount(ms, "/"); !ok {
		t.Fatal("every path has an owner")
	}
}
