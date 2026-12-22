// Command cookme runs the Grubmoire recipe server.
//
//	cookme                            serve (the default)
//	cookme users                      list accounts
//	cookme reset-password <username>  give an account a new temporary password
//	cookme healthcheck                exit 0 if the local server is healthy (for Docker)
//	cookme version                    print the version
//
// Configuration is optional: COOKME_ADDR (default :8080) and COOKME_DATA_DIR
// (default ./data; /data in the Docker image). Started as root, Grubmoire runs
// as the data directory's owner, or as PUID/PGID when set. Everything else is
// set in the browser.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/tylxr59/cookme/internal/recipes"
	"github.com/tylxr59/cookme/internal/server"
	"github.com/tylxr59/cookme/internal/store"
)

var version = "dev"

func main() {
	log.SetFlags(log.LstdFlags)
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve", "users", "reset-password":
		if err := dropPrivileges(dataDir()); err != nil {
			fmt.Fprintln(os.Stderr, "cookme:", err)
			os.Exit(1)
		}
	}
	switch cmd {
	case "serve":
		err = serve()
	case "users":
		err = listUsers()
	case "reset-password":
		err = resetPassword(os.Args[2:])
	case "healthcheck":
		err = healthcheck()
	case "version", "--version", "-v":
		fmt.Println("cookme", version)
	case "help", "--help", "-h":
		fmt.Println("Usage: cookme [serve | users | reset-password <username> | healthcheck | version]")
	default:
		err = fmt.Errorf("unknown command %q (try: serve, users, reset-password, healthcheck, version)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "cookme:", err)
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func dataDir() string { return env("COOKME_DATA_DIR", "data") }
func dbPath() string  { return filepath.Join(dataDir(), "cookme.db") }

func serve() error {
	addr := env("COOKME_ADDR", ":8080")
	st, err := store.Open(dbPath())
	if err != nil {
		return fmt.Errorf("open database %s as user %d:%d: %w\n"+
			"Make the data folder writable by that user, or set PUID and PGID to its owner", dbPath(), os.Getuid(), os.Getgid(), err)
	}
	defer st.Close()
	recipeStore, err := recipes.Open(dataDir())
	if err != nil {
		return fmt.Errorf("open recipe folders in %s: %w", dataDir(), err)
	}
	srv, err := server.New(server.Options{Store: st, Recipes: recipeStore, DataDir: dataDir(), Version: version})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go prune(ctx, st, srv)

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("Grubmoire %s listening on %s, data in %s (%d recipes)", version, listener.Addr(), dataDir(), recipeStore.Count())
	if done, _ := st.Setting(ctx, store.SettingSetupComplete); done == "" {
		log.Printf("Not set up yet: open Grubmoire in a browser to finish setting it up.")
	}

	errs := make(chan error, 1)
	go func() { errs <- httpServer.Serve(listener) }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	log.Printf("shutting down")
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func prune(ctx context.Context, st *store.Store, srv *server.Server) {
	for {
		if err := st.Prune(ctx); err != nil && ctx.Err() == nil {
			log.Printf("prune: %v", err)
		}
		srv.Prune(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

func listUsers() error {
	st, err := store.Open(dbPath())
	if err != nil {
		return err
	}
	defer st.Close()
	users, err := st.Users(context.Background())
	if err != nil {
		return err
	}
	if len(users) == 0 {
		fmt.Println("No accounts: sign-in is off and anyone with the link can use the cookbook.")
		return nil
	}
	for _, u := range users {
		role := ""
		if u.Admin {
			role = " (admin)"
		}
		fmt.Printf("%s%s\n", u.Username, role)
	}
	return nil
}

func resetPassword(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: cookme reset-password <username> (see `cookme users`)")
	}
	st, err := store.Open(dbPath())
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	user, err := st.UserByName(ctx, args[0])
	if err != nil {
		return fmt.Errorf("no account named %q (see `cookme users`)", args[0])
	}
	password := store.TemporaryPassword()
	if err := st.SetPassword(ctx, user.ID, password); err != nil {
		return err
	}
	fmt.Printf("Temporary password for %s: %s\n", user.Username, password)
	fmt.Println("They've been signed out everywhere. Sign in with it, then change it in Settings.")
	return nil
}

func healthcheck() error {
	_, port, err := net.SplitHostPort(env("COOKME_ADDR", ":8080"))
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
