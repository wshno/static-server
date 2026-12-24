// static-server serves a directory of static files: a single-page app, a prebuilt web UI, or a
// directory another container writes to. One configurable binary with no dependencies beyond the
// Go standard library, so the distroless image it ships in carries nothing else for a scanner to
// flag. The serving itself is in the staticserver package, which other programs can import. See README.md
// for the configuration file.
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
	"syscall"
	"time"

	"github.com/wshno/static-server/staticserver"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// drainTimeout is how long open requests get to finish after SIGTERM or SIGINT.
const drainTimeout = 10 * time.Second

func main() {
	configPath := flag.String("config", "", "configuration file (default $STATIC_SERVER_CONFIG, else "+staticserver.DefaultConfigPath+" when it exists)")
	healthcheck := flag.Bool("healthcheck", false, "request / on the configured address and exit 0 if the server answers; for a container HEALTHCHECK, since the image has no shell or curl")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	explicit := true
	if *configPath == "" {
		*configPath = os.Getenv("STATIC_SERVER_CONFIG")
	}
	if *configPath == "" {
		*configPath, explicit = staticserver.DefaultConfigPath, false
	}
	cfg, err := staticserver.LoadConfig(*configPath, explicit)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	if *healthcheck {
		if err := staticserver.Healthcheck(cfg.Listen); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	s, err := staticserver.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("static-server %s: serving %s on %s (%d mounts, %d rules)", version, cfg.Root, cfg.Listen, len(cfg.Mounts), len(cfg.Rules))
	if err := serve(ctx, srv, srv.ListenAndServe, drainTimeout); err != nil {
		log.Fatal(err)
	}
}

// serve runs listen, which is srv.ListenAndServe outside the tests, until ctx is done, and then gives
// open requests up to drain to finish. listen returns as soon as the shutdown starts, so serve waits
// for Shutdown itself: the process exits when serve returns.
func serve(ctx context.Context, srv *http.Server, listen func() error, drain time.Duration) error {
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), drain)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()

	if err := listen(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-drained
	return nil
}
