package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/devsongyang/openstack-image-builder/internal/app"
	"github.com/devsongyang/openstack-image-builder/internal/pipeline"
	"github.com/devsongyang/openstack-image-builder/internal/profile"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	workDir := flag.String("workdir", "/root/image-build", "working directory for runs and artifacts")
	dryRun := flag.Bool("dry-run", false, "simulation mode: no root, nbd, or multi-GB downloads required")
	flag.Parse()

	if *dryRun && *workDir == "/root/image-build" {
		if os.Geteuid() != 0 {
			*workDir = "./data"
		}
	}

	profiles, err := profile.LoadEmbedded()
	if err != nil {
		log.Fatalf("load profiles: %v", err)
	}
	if err := app.EnsureWorkDir(*workDir); err != nil {
		log.Fatalf("workdir: %v", err)
	}

	mgr := pipeline.New(*workDir, profiles, *dryRun)
	srv := &app.Server{Manager: mgr, Profiles: profiles, ForceDry: *dryRun}

	httpSrv := &http.Server{Addr: *listen, Handler: srv.Handler()}
	go func() {
		mode := "real"
		if *dryRun {
			mode = "dry-run"
		}
		log.Printf("OpenStack image builder wizard listening on http://%s (%s, workdir=%s)", *listen, mode, *workDir)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	sig := <-ch
	log.Printf("received %s, cleaning up", sig)
	mgr.CleanupAll()
	_ = httpSrv.Close()
	fmt.Println("shutdown complete")
}
