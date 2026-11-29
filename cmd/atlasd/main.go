package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/Cypher-CP0/atlas/internal/store"
	"github.com/Cypher-CP0/atlas/internal/web"
)

func main() {
	path := flag.String("db", "atlas.sqlite", "SQLite database path")
	port := flag.Int("port", 8080, "loopback port (0 selects a free port)")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := serve(ctx, *path, *port); err != nil {
		fmt.Fprintln(os.Stderr, "atlasd:", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, path string, port int) error {
	if flag.NArg() != 0 || port < 0 || port > 65535 {
		return errors.New("use --db and a --port between 0 and 65535 (see atlasd --help)")
	}
	db, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	defer db.Close()
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	address := listener.Addr().String()
	server := &http.Server{
		Handler:           web.New(ctx, db, address),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	fmt.Println("Atlas is listening at http://" + address)
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		<-serveErr
		return nil
	}
}
