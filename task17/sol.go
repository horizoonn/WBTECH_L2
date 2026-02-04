package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

func main() {
	timeout := flag.Duration("timeout", 10*time.Second, "connection timeout")
	flag.Parse()

	if flag.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "usage: telnet [--timeout=10s] <host> <port>")
		os.Exit(2)
	}

	host, port := flag.Arg(0), flag.Arg(1)
	addr := net.JoinHostPort(host, port)

	d := net.Dialer{Timeout: *timeout}
	conn, err := d.Dial("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer conn.Close()

	var once sync.Once
	stop := make(chan struct{})

	terminate := func() {
		once.Do(func() {
			_ = conn.Close()
			close(stop)
		})
	}

	go func() {
		_, _ = io.Copy(os.Stdout, conn)
		terminate()
	}()

	go func() {
		_, _ = io.Copy(conn, os.Stdin)

		if cw, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		terminate()
	}()

	<-stop
}
