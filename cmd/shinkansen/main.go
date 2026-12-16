// Command shinkansen runs lichess bots and a web control panel for them.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"shinkansen/internal/bot"
	"shinkansen/internal/config"
	"shinkansen/internal/schedule"
	"shinkansen/internal/store"
	"shinkansen/internal/web"
)

func main() {
	var (
		listen     = flag.String("listen", "127.0.0.1:8080", "address for the web control panel")
		dataDir    = flag.String("data", "./data", "directory for bot configs, history and login")
		adminUser  = flag.String("admin-user", "admin", "admin username (used when creating the login)")
		resetPass  = flag.Bool("reset-password", false, "generate a new admin password and print it")
		importYAML = flag.String("import", "", "import a lichess-bot config.yml as a new bot, then continue")
		importName = flag.String("import-name", "", "name for the imported bot (default: from the config)")
		tlsCert    = flag.String("tls-cert", "", "TLS certificate file (enables HTTPS)")
		tlsKey     = flag.String("tls-key", "", "TLS key file")
		noAuto     = flag.Bool("no-autostart", false, "do not start bots marked auto_start")
		behindProx = flag.Bool("behind-proxy", false, "trust X-Forwarded-For/-Proto from a reverse proxy on localhost (e.g. Caddy)")
	)
	flag.Parse()
	log.SetFlags(log.LstdFlags)

	st, err := store.Open(*dataDir)
	if err != nil {
		log.Fatalf("data dir: %v", err)
	}
	if err := ensureLogin(st, *adminUser, *resetPass); err != nil {
		log.Fatalf("login setup: %v", err)
	}

	mgr := bot.NewManager(st)
	ids, err := st.ListBotIDs()
	if err != nil {
		log.Fatalf("listing bots: %v", err)
	}
	for _, id := range ids {
		cfg, err := st.LoadBot(id)
		if err != nil {
			log.Printf("warning: %v", err)
			if cfg == nil {
				continue
			}
		}
		if _, err := mgr.Add(id, cfg, false); err != nil {
			log.Printf("warning: %s: %v", id, err)
		}
	}

	if *importYAML != "" {
		if err := importConfig(mgr, *importYAML, *importName); err != nil {
			log.Fatalf("import: %v", err)
		}
	}

	if !*noAuto {
		for _, b := range mgr.List() {
			if b.Config().AutoStart {
				if err := b.Start(); err != nil {
					log.Printf("auto-start %s: %v", b.ID(), err)
				}
			}
		}
	}

	bg, stopBg := context.WithCancel(context.Background())
	defer stopBg()
	sched, err := schedule.New(st, func() { mgr.Hub.Publish(bot.Event{Kind: "schedules", Time: time.Now()}) })
	if err != nil {
		// Carry on without it rather than overwrite a file that can be fixed.
		log.Printf("warning: tournament scheduler is off: %v", err)
		sched = nil
	} else {
		go sched.Run(bg)
	}

	srv := &http.Server{
		Addr:              *listen,
		Handler:           webHandler(mgr, st, sched, *tlsCert != "", *behindProx),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		scheme := "http"
		if *tlsCert != "" {
			scheme = "https"
		}
		log.Printf("shinkansen %s control panel on %s://%s", bot.VersionString(), scheme, *listen)
		var err error
		if *tlsCert != "" {
			err = srv.ListenAndServeTLS(*tlsCert, *tlsKey)
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("web server: %v", err)
		}
	}()

	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	stopBg()
	log.Printf("Shutting down: finishing running games (press Ctrl-C again to quit now)")
	done := make(chan struct{})
	go func() { mgr.StopAll(true); close(done) }()
	select {
	case <-done:
	case <-sig:
		log.Printf("Forcing shutdown")
		go mgr.StopAll(false)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func randomPassword() string {
	b := make([]byte, 15)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ensureLogin creates the admin login on first run. The password comes
// from SHINKANSEN_ADMIN_PASSWORD or is generated and printed once.
func ensureLogin(st *store.Store, user string, reset bool) error {
	a, err := st.LoadAuth()
	if err != nil {
		return err
	}
	if a != nil && !reset {
		return nil
	}
	if a != nil {
		user = a.Username
	}
	pw := os.Getenv("SHINKANSEN_ADMIN_PASSWORD")
	generated := pw == ""
	if generated {
		pw = randomPassword()
	}
	if err := st.SetPassword(user, pw); err != nil {
		return err
	}
	if generated {
		fmt.Fprintf(os.Stderr, "\n  Control panel login created\n    username: %s\n    password: %s\n  (change it from the panel; this is shown only once)\n\n", user, pw)
	} else {
		log.Printf("Control panel login %q set from SHINKANSEN_ADMIN_PASSWORD", user)
	}
	return nil
}

func importConfig(mgr *bot.Manager, path, name string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	cfg, err := config.Parse(data)
	if err != nil {
		return err
	}
	if name != "" {
		cfg.Name = name
	}
	if cfg.Name == "" {
		cfg.Name = "Imported bot"
	}
	id := store.NewID(cfg.Name)
	for i := 2; mgr.Get(id) != nil; i++ {
		id = fmt.Sprintf("%s-%d", store.NewID(cfg.Name), i)
	}
	if _, err := mgr.Add(id, cfg, true); err != nil {
		return err
	}
	log.Printf("Imported %s as bot %q", path, id)
	return nil
}

func webHandler(mgr *bot.Manager, st *store.Store, sched *schedule.Scheduler, secure, behindProxy bool) http.Handler {
	ws := web.New(mgr, st, secure)
	ws.TrustProxy = behindProxy
	ws.Schedules = sched
	return ws.Handler()
}
