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
	"strings"
	"sync"
	"syscall"
	"time"
)

const version = "1.1.0"

func main() {
	configPath := flag.String("config", "config.yaml", "the settings file; the mail known is kept beside it")
	showVersion := flag.Bool("version", false, "print the version")
	setPassword := flag.Bool("set-password", false, "set the page's password, asked for on the terminal, and quit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	path, err := filepath.Abs(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	if *setPassword {
		if err := askPassword(&configFile{path: path}); err != nil {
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
	cfgFile := &configFile{path: path}
	logs := openLog(filepath.Join(cfgFile.dir(), "mighty-mail-filter.log"), 500)
	logger := log.New(io.MultiWriter(os.Stderr, logs), "", log.LstdFlags)
	cfg, err := cfgFile.read()
	if err != nil {
		return err
	}
	store, err := openStore(cfgFile.dir())
	if err != nil {
		return err
	}
	if meter, err = openMeter(cfgFile.dir()); err != nil {
		return err
	}
	history, err := openHistory(cfgFile.dir())
	if err != nil {
		return err
	}
	filter := &Filter{cfg: cfgFile, store: store, history: history, log: logger, wake: make(chan struct{}, 1)}
	srv := newServer(cfgFile, store, filter, logs)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go filter.Loop(ctx)
	go filter.ReviewLoop(ctx)
	httpSrv := &http.Server{Addr: cfg.Web.Listen, Handler: srv.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpSrv.Shutdown(shutdown)
	}()
	logger.Printf("mighty-mail-filter %s on %s", version, cfg.Web.Listen)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ringLog keeps the last lines logged, for the page's log — on disk too (path, if set), so a
// restart does not empty it: read back at the start, the file cut back to them now and then.
type ringLog struct {
	mu    sync.Mutex
	max   int
	lines []string
	path  string
	kept  int // lines in the file
}

// openLog is the log kept in path, its last max lines read back.
func openLog(path string, max int) *ringLog {
	l := &ringLog{max: max, path: path}
	if data, err := os.ReadFile(path); err == nil {
		if text := strings.TrimRight(string(data), "\n"); text != "" {
			l.lines = strings.Split(text, "\n")
		}
		l.kept = len(l.lines)
		if len(l.lines) > max {
			l.lines = l.lines[len(l.lines)-max:]
		}
	}
	return l
}

func (l *ringLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	add := strings.Split(strings.TrimRight(string(p), "\n"), "\n")
	l.lines = append(l.lines, add...)
	if len(l.lines) > l.max {
		l.lines = l.lines[len(l.lines)-l.max:]
	}
	if l.path != "" {
		l.kept += len(add)
		if l.kept > 2*l.max {
			// Cut back to what is shown: written whole, for its owner only.
			_ = writeFile(l.path, []byte(strings.Join(l.lines, "\n")+"\n"))
			l.kept = len(l.lines)
		} else if f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			f.WriteString(strings.Join(add, "\n") + "\n")
			f.Close()
		}
	}
	return len(p), nil
}

// Clear empties the log, on disk too.
func (l *ringLog) Clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines, l.kept = nil, 0
	if l.path == "" {
		return nil
	}
	if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (l *ringLog) Lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string{}, l.lines...)
}
