// Command client-creative-proofing-approval keeps an agency's creative
// proofing in one place: each asset gets a review link per client contact,
// the client pins comments on the exact spot of the exact version, and
// approves or asks for changes on the page. Every version, comment, decision
// and link is kept in an append-only, hash-chained record, and the WhatsApp
// messages that tell the client a version is ready are prepared for the
// studio to send from its own phone.
//
// It is one binary with no dependencies outside the Go standard library. The
// studio interface is served on the loopback address and answers only this
// computer. The review pages can also be served on a second address
// (-share-addr) that carries nothing but the review pages, for a client on the
// same network or behind a tunnel the studio sets up itself. The tool makes no
// outbound network connection of any kind.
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
	addr := flag.String("addr", "127.0.0.1:8080", "address of the studio interface; it answers this computer only")
	data := flag.String("data", "./client-creative-proofing-approval-data.json", "path to the local data file; uploaded files go in a folder beside it")
	share := flag.String("share-addr", "", "optional second address serving only the review pages, e.g. 0.0.0.0:25238 for clients on your network")
	flag.Parse()

	if err := run(*addr, *data, *share); err != nil {
		log.Fatalf("client-creative-proofing-approval: %v", err)
	}
}

func run(addr, data, share string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	srv := NewServer(store, ui, time.Now)

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("Client creative proofing and approval")
	out.Printf("  studio    http://%s  (this computer only)", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  files     %s", store.files)

	errs := make(chan error, 2)
	if share != "" {
		shareListener, err := net.Listen("tcp", share)
		if err != nil {
			return fmt.Errorf("could not listen on %s for review links: %w", share, err)
		}
		srv.shareListening = shareListener.Addr().String()
		out.Printf("  reviews   http://%s  (review pages only; anyone who can reach this address and holds a link can comment and decide)", srv.shareListening)
		go func() { errs <- serve(shareListener, srv.Share()) }()
	}
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	go func() { errs <- serve(listener, srv.Studio()) }()
	return <-errs
}

func serve(l net.Listener, h http.Handler) error {
	server := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Minute, // a 300 MiB upload on a slow line
		WriteTimeout:      15 * time.Minute, // a video streamed to a reviewer
		IdleTimeout:       2 * time.Minute,
	}
	if err := server.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
