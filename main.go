// Command bean-courier is one program for bean's delivery: a relay
// for notices of kind 1059 and a blob store for sealed packages, behind
// one secret segment of the path. Its state is plain files in one folder.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "the address to listen on")
	public := flag.String("public", "", "the public address, ws:// or wss://, a name, an optional port, and no path")
	secretFile := flag.String("secret-file", "", "the file that holds the secret")
	state := flag.String("state", "", "the folder of the state")
	flag.Parse()
	if err := run(*listen, *public, *secretFile, *state); err != nil {
		fmt.Fprintln(os.Stderr, "bean-courier:", err)
		os.Exit(1)
	}
}

func run(listen, public, secretFile, state string) error {
	if public == "" || secretFile == "" || state == "" {
		return fmt.Errorf("-public, -secret-file and -state are each needed")
	}
	// A file that every user can read is refused. systemd's credential is
	// 0440, owned by root, with an ACL for the service's own user.
	if fi, err := os.Stat(secretFile); err != nil || fi.Mode().Perm()&0o007 != 0 {
		return fmt.Errorf("the secret file can be read by every user: chmod 600 it")
	}
	b, err := os.ReadFile(secretFile)
	if err != nil {
		return fmt.Errorf("the secret file could not be read")
	}
	lg := log.New(os.Stderr, "", 0)
	lim := DefaultLimits()
	h, err := New(public, strings.TrimSpace(string(b)), state, lim, time.Now, lg)
	if err != nil {
		return err
	}
	srv := server(h, lim)
	srv.Addr = listen
	go h.Run()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-stop:
	}
	h.Close()
	ctx, cancel := context.WithTimeout(context.Background(), lim.Shutdown)
	defer cancel()
	srv.Shutdown(ctx)
	lg.Printf("stop")
	return nil
}
