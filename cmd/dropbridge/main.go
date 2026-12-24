// Command dropbridge is a temporary, portable web file server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/doccaz/dropbridge/internal/notify"
	"github.com/doccaz/dropbridge/internal/server"
	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/throttle"
	"github.com/doccaz/dropbridge/internal/ui"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return n
	}
	return def
}

func envDurationOr(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

func envDuration(key string) time.Duration {
	d, _ := time.ParseDuration(os.Getenv(key))
	return d
}

const keepAuditEvents = 50000

func main() {
	cwd, _ := os.Getwd()
	var (
		dataDir    = flag.String("data-dir", env("DROPBRIDGE_DATA", "./dropbridge-data"), "directory for the state database")
		parent     = flag.String("parent", env("DROPBRIDGE_PARENT", cwd), "only folders beneath this directory can be shared")
		pubAddr    = flag.String("public-addr", env("DROPBRIDGE_PUBLIC_ADDR", ":8080"), "listen address for the public (customer-facing) server; put TLS/tunnel in front")
		admAddr    = flag.String("admin-addr", env("DROPBRIDGE_ADMIN_ADDR", "127.0.0.1:8081"), "listen address for the admin server (keep on loopback)")
		admHosts   = flag.String("admin-hosts", env("DROPBRIDGE_ADMIN_HOSTS", ""), "extra comma-separated Host names allowed on the admin port (e.g. a tailnet name)")
		proxies    = flag.String("trusted-proxies", env("DROPBRIDGE_TRUSTED_PROXIES", "127.0.0.0/8,::1/128"), "comma-separated CIDRs of reverse proxies / tunnels whose CF-Connecting-IP / X-Forwarded-For is trusted")
		uploadTTL  = flag.Duration("upload-ttl", 24*time.Hour, "discard unfinished uploads idle for longer than this")
		closeAfter = flag.Duration("close-after", envDuration("DROPBRIDGE_CLOSE_AFTER"), "stop serving customers this long after FIRST start (e.g. 72h); later restarts keep the deadline; change it in the admin UI")
		publicURL  = flag.String("public-url", env("DROPBRIDGE_PUBLIC_URL", ""), "address customers use, e.g. https://files.example.org; the admin UI builds copied links from it (can be changed there)")
		trashDays  = flag.Int("trash-days", envInt("DROPBRIDGE_TRASH_DAYS", 7), "how many days what the administrator deletes stays recoverable in the share's trash")
		minFreeMB  = flag.Int("min-free-mb", envInt("DROPBRIDGE_MIN_FREE_MB", 1024), "refuse an upload that would leave less than this many MiB free on the disk (0 switches the guard off)")
		notifyURL  = flag.String("notify-url", env("DROPBRIDGE_NOTIFY_URL", ""), "webhook that is told about uploads, downloads, first openings, full quotas and low disk (Slack, Discord, ntfy or generic JSON). It is a secret: prefer the environment variable, which does not show in the process list. It only seeds the setting on the first start; the admin page changes it afterwards")
		notifyFmt  = flag.String("notify-format", env("DROPBRIDGE_NOTIFY_FORMAT", "auto"), "auto, slack, discord, ntfy or json (auto picks from the address)")
		directMax  = flag.Duration("direct-link-max", envDurationOr("DROPBRIDGE_DIRECT_LINK_MAX", 24*time.Hour), "the longest a direct download link (a signed address for one file, for scripts and servers) may live; 0 turns direct links off")
		delUploads = flag.Duration("delete-uploads-after", envDurationOr("DROPBRIDGE_DELETE_UPLOADS_AFTER", 0), "delete files customers uploaded this long after they arrived (0 = never). Only files that arrived through an upload, and are unchanged, are ever deleted; try --retention-dry-run first")
		forgetIPs  = flag.Duration("forget-ips-after", envDurationOr("DROPBRIDGE_FORGET_IPS_AFTER", 0), "blank the client address in the activity log after this long (0 = keep it)")
		retDry     = flag.Bool("retention-dry-run", os.Getenv("DROPBRIDGE_RETENTION_DRY_RUN") == "1", "with --delete-uploads-after: only log what would be deleted, delete nothing")
		resetAdmn  = flag.Bool("reset-admin-token", false, "generate a new admin token and exit")
		showVer    = flag.Bool("version", false, "print the version, project address and licence, then exit")
		health     = flag.Bool("healthcheck", false, "probe the public listener's /healthz and exit 0 if healthy (for container health checks)")
	)
	flag.Parse()

	if *showVer {
		commit, built := buildInfo()
		fmt.Print(versionText(version, commit, built))
		return
	}

	if *health {
		if err := healthcheck(*pubAddr); err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}
		return
	}

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(filepath.Join(*dataDir, "dropbridge.sqlite"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	hash, tok, err := server.EnsureAdminToken(st, *resetAdmn)
	if err != nil {
		log.Fatal(err)
	}
	if tok != "" {
		fmt.Printf("\n  Admin token (shown once, store it safely):\n\n    %s\n\n", tok)
	}
	if *resetAdmn {
		return
	}

	var hosts []string
	for _, h := range strings.Split(*admHosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	absParent, err := filepath.Abs(*parent)
	if err != nil {
		log.Fatal(err)
	}

	sessionKey, err := server.EnsureSessionKey(st)
	if err != nil {
		log.Fatal(err)
	}
	var trusted []netip.Prefix
	for _, c := range strings.Split(*proxies, ",") {
		if c = strings.TrimSpace(c); c == "" {
			continue
		}
		pre, err := netip.ParsePrefix(c)
		if err != nil {
			log.Fatalf("invalid --trusted-proxies entry %q: %v", c, err)
		}
		trusted = append(trusted, pre)
	}

	limits := throttle.NewGroup()
	if v, ok, _ := st.Setting(server.SettingGlobalKbps); ok {
		if k, err := strconv.ParseInt(v, 10, 64); err == nil {
			limits.SetGlobal(k)
		}
	}

	gate, err := server.NewGate(st)
	if err != nil {
		log.Fatal(err)
	}
	if err := gate.Seed(*closeAfter, time.Now()); err != nil {
		log.Fatal(err)
	}
	if t := gate.ClosesAt(); !t.IsZero() {
		log.Printf("public side closes at %s", t.Format(time.RFC3339))
	}

	if err := server.SeedPublicURL(st, *publicURL); err != nil {
		log.Fatalf("--public-url: %v", err)
	}

	notifier := notify.NewSwitch(notify.Config{Logf: log.Printf})
	if err := server.LoadNotify(st, notifier, *notifyURL, *notifyFmt); err != nil {
		log.Fatalf("notifications: %v", err)
	}
	if notifier.Enabled() {
		log.Printf("notifications on (%s)", notifier.Describe())
	}
	defer notifier.Close(5 * time.Second)
	public := server.NewPublic(server.PublicConfig{Gate: gate, Store: st, Throttle: limits, SessionKey: sessionKey, TrustedProxies: trusted, UI: ui.Handler("index.html"), MinFree: int64(*minFreeMB) << 20, Notify: notifier, DirectMax: *directMax, DeleteUploadsAfter: *delUploads})
	commit, built := buildInfo()
	admin := server.NewAdmin(server.AdminConfig{About: server.AboutInfo{Version: version, Commit: commit, Built: built}, TrashKeepDays: *trashDays, MinFree: int64(*minFreeMB) << 20, Notify: notifier, DeleteUploadsAfter: *delUploads, ForgetIPsAfter: *forgetIPs, RetentionDryRun: *retDry, Store: st, Parent: absParent, TokenHash: hash, AllowedHosts: hosts,
		UI: ui.Handler("admin.html"), Throttle: limits, Gate: gate, OnRevoke: limits.Forget})

	bg, cancelBG := context.WithCancel(context.Background())
	defer cancelBG()
	go func() { // finish checksums interrupted by a restart
		if err := server.ResumeHashes(bg, st); err != nil && bg.Err() == nil {
			log.Printf("resume hashes: %v", err)
		}
	}()
	if *delUploads > 0 || *forgetIPs > 0 {
		go runRetention(bg, st, *delUploads, *forgetIPs, *retDry)
	}
	go func() { // free staging files and quota of abandoned uploads
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			if n, err := server.SweepUploads(bg, st, time.Now().Add(-*uploadTTL)); err != nil {
				log.Printf("sweep: %v", err)
			} else if n > 0 {
				log.Printf("sweep: discarded %d abandoned uploads", n)
			}
			if n, err := server.PurgeExpiredTrash(bg, st, time.Now().AddDate(0, 0, -*trashDays)); err != nil {
				log.Printf("trash sweep: %v", err)
			} else if n > 0 {
				log.Printf("sweep: deleted %d items that had been in the trash for more than %d days", n, *trashDays)
			}
			if err := st.TrimAudit(keepAuditEvents); err != nil {
				log.Printf("audit trim: %v", err)
			}
			select {
			case <-bg.Done():
				return
			case <-t.C:
			}
		}
	}()

	srvs := []*http.Server{
		{Addr: *pubAddr, Handler: public, ReadHeaderTimeout: 10 * time.Second},
		{Addr: *admAddr, Handler: admin, ReadHeaderTimeout: 10 * time.Second},
	}
	errc := make(chan error, len(srvs))
	for _, s := range srvs {
		go func() { errc <- s.ListenAndServe() }()
	}
	log.Printf("dropbridge %s: public on %s, admin on %s, sharing beneath %s", version, *pubAddr, *admAddr, absParent)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, s := range srvs {
		s.Shutdown(sctx)
	}
}

// runRetention keeps the data a server holds from piling up: it deletes old uploads and forgets old client addresses,
// each only if switched on. On start it says how much it would delete, and waits a couple of minutes before the first
// real sweep so that a mistake in the setting can be noticed and stopped; after that it runs every hour.
func runRetention(ctx context.Context, st *store.Store, uploadsAfter, ipsAfter time.Duration, dry bool) {
	if uploadsAfter > 0 {
		r, err := server.SweepRetention(ctx, st, server.RetentionConfig{UploadsAfter: uploadsAfter, DryRun: true})
		switch {
		case err != nil:
			log.Printf("retention: %v", err)
		case dry:
			log.Printf("retention (dry run): %d uploads older than %s would be deleted now (%d bytes); nothing is deleted while --retention-dry-run is set", r.WouldDelete, uploadsAfter, r.Bytes)
		default:
			log.Printf("retention: %d uploads older than %s will be deleted in 2 minutes (%d bytes); stop the server to cancel", r.WouldDelete, uploadsAfter, r.Bytes)
		}
	}
	first := time.NewTimer(2 * time.Minute)
	defer first.Stop()
	select {
	case <-ctx.Done():
		return
	case <-first.C:
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if uploadsAfter > 0 && !dry {
			if r, err := server.SweepRetention(ctx, st, server.RetentionConfig{UploadsAfter: uploadsAfter}); err != nil {
				log.Printf("retention: %v", err)
			} else if r.Deleted+r.Modified+r.Missing+r.Errors > 0 {
				log.Printf("retention: deleted %d uploads (%d bytes); %d changed since they arrived and were kept, %d already gone, %d could not be checked", r.Deleted, r.Bytes, r.Modified, r.Missing, r.Errors)
			}
		}
		if ipsAfter > 0 {
			if n, err := st.ForgetIPs(time.Now().Add(-ipsAfter)); err != nil {
				log.Printf("retention: %v", err)
			} else if n > 0 {
				log.Printf("retention: forgot the client address of %d activity-log entries", n)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
