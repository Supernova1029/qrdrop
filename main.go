// Lempar sends files between a computer and a phone over the local network.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

var version = "dev" // set by the release build

const usage = `lempar sends files between this computer and a phone on the same Wi-Fi.

  lempar <file or folder>...   send to the phone
  lempar -r [folder]           receive from the phone (into this folder by default)

Options, before the files:
  -ip <address>   use this address of the computer instead of guessing
  -port <number>  use this port instead of a free one
  -version        show the version
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "lempar:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("lempar", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	receive := flags.Bool("r", false, "")
	ip := flags.String("ip", "", "")
	port := flags.Int("port", 0, "")
	showVersion := flags.Bool("version", false, "")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Print(usage)
		return nil
	} else if err != nil {
		return fmt.Errorf("%w (see lempar -h)", err)
	}
	if *showVersion {
		fmt.Println("lempar", version)
		return nil
	}

	s := &server{token: newToken(), log: func(format string, args ...any) {
		fmt.Printf("  "+format+"\n", args...)
	}}
	var title string
	switch {
	case *receive:
		if flags.NArg() > 1 {
			return errors.New("-r takes only one folder")
		}
		dir := "."
		if flags.NArg() == 1 {
			dir = flags.Arg(0)
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		if info, err := os.Stat(abs); os.IsNotExist(err) {
			return fmt.Errorf("%s does not exist", dir)
		} else if err != nil {
			return err
		} else if !info.IsDir() {
			return fmt.Errorf("%s is not a folder", dir)
		}
		s.dir = abs
		title = "Receiving into " + abs
	case flags.NArg() == 0:
		fmt.Print(usage)
		return nil
	default:
		items, err := newItems(flags.Args())
		if err != nil {
			return err
		}
		s.items = items
		title = "Sending " + items[0].Name
		if len(items) > 1 {
			title = fmt.Sprintf("Sending %d items", len(items))
		}
	}

	host := *ip
	var others []address
	if host == "" {
		found, err := localAddresses()
		if err != nil {
			return err
		}
		host, others = found[0].ip.String(), found[1:]
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(*port)))
	if err != nil {
		return err
	}

	url := fmt.Sprintf("http://%s/%s/", listener.Addr(), s.token)
	code, err := encodeQR(url)
	if err != nil {
		return err
	}
	fmt.Printf("\n  %s\n\n%s\n  Scan the code with your phone, or open:\n  %s\n\n",
		title, code.render(enableColour(os.Stdout)), url)
	if len(others) > 0 {
		fmt.Println("  Page not loading? This computer has other addresses to try:")
		for _, a := range others {
			fmt.Printf("    -ip %-15s  %s\n", a.ip, a.adapter)
		}
		fmt.Println()
	}
	fmt.Print("  Press Ctrl+C to stop.\n\n")

	return serve(listener, s)
}

// serve runs until Ctrl+C, then drops what is still being transferred.
func serve(listener net.Listener, s *server) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	srv.Close()
	s.active.Wait() // unfinished uploads delete their .part files
	return nil
}
