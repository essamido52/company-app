// Command fakeprovider runs the local OpenRouter-shaped fake provider.
// It prints "LISTEN <host:port>" on its first line so scripts can read the address.
package main

import (
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"

	"companyapp/fakeprovider"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "listen address")
	flag.Parse()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("LISTEN", ln.Addr().String())
	_ = http.Serve(ln, fakeprovider.New().Handler())
}
