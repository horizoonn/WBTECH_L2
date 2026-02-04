package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"task18/internal/calendar"
	"task18/internal/httpapi"
)

func main() {
	defaultPort := "8080"
	if p := os.Getenv("PORT"); p != "" {
		defaultPort = p
	}

	port := flag.String("port", defaultPort, "server port")
	flag.Parse()

	store := calendar.NewStore()
	srv := httpapi.NewServer(store)

	server := &http.Server{
		Addr:              ":" + *port,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	fmt.Printf("listening on %s\n", server.Addr)
	if err := server.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
