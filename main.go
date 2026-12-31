// Command bean-courier is one program for bean's delivery: a relay
// for notices of kind 1059 and a blob store for sealed packages, private
// by default. Open service requires separate state and write permission.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	if err := command(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bean-courier:", err)
		os.Exit(1)
	}
}

func command(args []string) error {
	flags := flag.NewFlagSet("bean-courier", flag.ExitOnError)
	listen := flags.String("listen", "127.0.0.1:8080", "the address to listen on")
	public := flags.String("public", "", "the public relay origin, with no path")
	state := flags.String("state", "", "private or open state folder, never shared")
	secretFile := flags.String("secret-file", "", "private mode only, the file that holds the path secret")
	open := flags.Bool("open", false, "serve an open inbox and public hash reads instead of the private service")
	writeFile := flags.String("write-file", "", "open mode only, the operator's HTTPS origin and write code")
	readers := flags.String("readers-file", "", "open mode only, one hosted delivery public key per line")
	all := flags.Bool("all-readers", false, "open mode only, host mailboxes for every delivery key")
	flags.Parse(args)
	supplied := make(map[string]bool)
	flags.Visit(func(f *flag.Flag) { supplied[f.Name] = true })
	var err error
	switch {
	case flags.NArg() != 0:
		err = fmt.Errorf("unexpected arguments")
	case *open:
		if supplied["secret-file"] {
			err = fmt.Errorf("-secret-file is for private mode only")
			break
		}
		var h *Host
		h, err = openHost(*public, *state, *writeFile, *readers, *all, DefaultLimits(), time.Now, log.New(os.Stderr, "", 0))
		if err == nil {
			err = serve(*listen, h)
		}
	case supplied["write-file"] || supplied["readers-file"] || supplied["all-readers"]:
		err = fmt.Errorf("write and reader options require -open")
	default:
		// Only a private instance inherits the existing service's paths.
		if d := os.Getenv("CREDENTIALS_DIRECTORY"); !supplied["secret-file"] && d != "" {
			*secretFile = d + "/secret"
		}
		if !supplied["state"] {
			*state = os.Getenv("STATE_DIRECTORY")
		}
		err = run(*listen, *public, *secretFile, *state)
	}
	return err
}

func run(listen, public, secretFile, state string) error {
	if public == "" || secretFile == "" || state == "" {
		return fmt.Errorf("-public, -secret-file and -state are each needed")
	}
	b, err := configFile(secretFile, 4096)
	if err != nil {
		return err
	}
	h, err := New(public, strings.TrimSpace(string(b)), state, DefaultLimits(), time.Now, log.New(os.Stderr, "", 0))
	if err != nil {
		return err
	}
	return serve(listen, h)
}

func configFile(secretFile string, max int64) ([]byte, error) {
	// A secret file is for its owner only. systemd's credential is 0440,
	// owned by root, with an ACL for the service's own user: in the folder
	// of credentials, a group may read.
	fi, err := os.Stat(secretFile)
	if err != nil {
		return nil, fmt.Errorf("the configuration file is not there: %s", secretFile)
	}
	mask := fs.FileMode(0o077)
	if d := os.Getenv("CREDENTIALS_DIRECTORY"); d != "" && filepath.Dir(secretFile) == filepath.Clean(d) {
		mask = 0o007
	}
	if fi.Mode().Perm()&mask != 0 {
		return nil, fmt.Errorf("others can read the configuration file: chmod 600 %s", secretFile)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular configuration file")
	}
	f, err := os.Open(secretFile)
	if err != nil {
		return nil, fmt.Errorf("the configuration file could not be opened")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max {
		return nil, fmt.Errorf("the configuration file is too long or unreadable")
	}
	return b, nil
}

func serve(listen string, h *Host) error {
	lim, lg := h.lim, h.log
	srv := server(h, lim)
	srv.Addr = listen
	swept := make(chan struct{})
	go func() { h.Run(); close(swept) }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		h.Close()
		<-swept
		h.Unlock()
		return err
	case <-stop:
	}
	h.Close()
	ctx, cancel := context.WithTimeout(context.Background(), lim.Shutdown)
	defer cancel()
	srv.Shutdown(ctx)
	<-swept
	h.Unlock()
	lg.Printf("stop")
	return nil
}
