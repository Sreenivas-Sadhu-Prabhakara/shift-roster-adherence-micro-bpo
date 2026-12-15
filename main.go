// Command shift-roster-adherence-micro-bpo builds 24x7 rosters for a small BPO
// or virtual-assistant shop, in the time zones its clients buy hours in, and
// measures what actually happened against them.
//
// It answers the three questions a spreadsheet cannot: is every hour we sold
// covered, was the agent in seat at the times we rostered, and how many of the
// hours worked fall inside the night window and past the eight-hour day — the
// two figures payroll needs and the two a shop most often gets wrong.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: there is no telemetry, no update check, and no link
// to any payroll or workforce service.
//
// The attendance log is append-only. Entries are never edited and never
// deleted; a wrong one is corrected by appending another that supersedes it,
// with a reason, and both stay in the record.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./shift-roster-adherence-micro-bpo-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("shift-roster-adherence-micro-bpo: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Shift roster and adherence for a micro-BPO")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
