// mighty-mail-filter: an intelligent mail filter with a web page. It reads IMAP mailboxes,
// lets Claude tell spam, coupons and kinds of mail apart, learns from what is marked as spam,
// and answers questions about the mail — "delete all newsletters from shops older than a
// month" — with a list to check before anything happens.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"mighty-mail-filter/internal/ai"
	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/filter"
	"mighty-mail-filter/internal/store"
	"mighty-mail-filter/internal/web"
)

func main() {
	configPath := flag.String("config", "config.yaml", "the settings file; the mail known is kept beside it")
	showVersion := flag.Bool("version", false, "print the version")
	setPassword := flag.Bool("set-password", false, "set the page's password, asked for on the terminal, and quit")
	flag.Parse()
	if *showVersion {
		fmt.Println(config.Version)
		return
	}
	path, err := filepath.Abs(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	if *setPassword {
		if err := askPassword(&config.ConfigFile{Path: path}); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Password set. The page asks for it from now on.")
		return
	}
	if err := serve(path); err != nil {
		log.Fatal(err)
	}
}

func serve(path string) error {
	cfgFile := &config.ConfigFile{Path: path}
	logs := web.OpenLog(filepath.Join(cfgFile.Dir(), "mighty-mail-filter.log"), 500)
	logger := log.New(io.MultiWriter(os.Stderr, logs), "", log.LstdFlags)
	cfg, err := cfgFile.Read()
	if err != nil {
		return err
	}
	index, err := store.OpenStore(cfgFile.Dir())
	if err != nil {
		return err
	}
	if ai.Spending, err = ai.OpenMeter(cfgFile.Dir()); err != nil {
		return err
	}
	history, err := store.OpenHistory(cfgFile.Dir())
	if err != nil {
		return err
	}
	flt := &filter.Filter{Cfg: cfgFile, Store: index, History: history, Log: logger, Wakeup: make(chan struct{}, 1)}
	srv := web.NewServer(cfgFile, index, flt, logs)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go flt.Loop(ctx)
	go flt.ReviewLoop(ctx)
	go flt.BackupLoop(ctx)
	go flt.DigestLoop(ctx)
	httpSrv := &http.Server{Addr: cfg.Web.Listen, Handler: srv.Routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpSrv.Shutdown(shutdown)
	}()
	logger.Printf("mighty-mail-filter %s on %s", config.Version, cfg.Web.Listen)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
