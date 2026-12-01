// Command dropbridge is a temporary, portable web file server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/doccaz/dropbridge/internal/server"
	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/ui"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	cwd, _ := os.Getwd()
	var (
		dataDir   = flag.String("data-dir", env("DROPBRIDGE_DATA", "./dropbridge-data"), "directory for the state database")
		parent    = flag.String("parent", env("DROPBRIDGE_PARENT", cwd), "only folders beneath this directory can be shared")
		pubAddr   = flag.String("public-addr", env("DROPBRIDGE_PUBLIC_ADDR", ":8080"), "listen address for the public (customer-facing) server; put TLS/tunnel in front")
		admAddr   = flag.String("admin-addr", env("DROPBRIDGE_ADMIN_ADDR", "127.0.0.1:8081"), "listen address for the admin server (keep on loopback)")
		admHosts  = flag.String("admin-hosts", env("DROPBRIDGE_ADMIN_HOSTS", ""), "extra comma-separated Host names allowed on the admin port (e.g. a tailnet name)")
		resetAdmn = flag.Bool("reset-admin-token", false, "generate a new admin token and exit")
	)
	flag.Parse()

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

	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	public.Handle("/", ui.Handler("index.html"))

	admin := server.NewAdmin(server.AdminConfig{Store: st, Parent: absParent, TokenHash: hash, AllowedHosts: hosts, UI: ui.Handler("admin.html")})

	srvs := []*http.Server{
		{Addr: *pubAddr, Handler: public, ReadHeaderTimeout: 10 * time.Second},
		{Addr: *admAddr, Handler: admin, ReadHeaderTimeout: 10 * time.Second},
	}
	errc := make(chan error, len(srvs))
	for _, s := range srvs {
		go func() { errc <- s.ListenAndServe() }()
	}
	log.Printf("public on %s, admin on %s, sharing beneath %s", *pubAddr, *admAddr, absParent)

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
