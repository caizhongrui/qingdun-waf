// Minimal unprivileged HTTP fixture for the disposable Docker network.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"sync/atomic"
)

func main() {
	var hits atomic.Int64
	err := http.ListenAndServe(":8080", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "incomplete", 400)
			return
		}
		fmt.Fprintf(w, "%s %d", os.Args[1], hits.Add(1))
		if os.Args[1] == "echo" {
			fmt.Fprintf(w, " %s %s ", r.Method, r.RequestURI)
			w.Write(payload)
		}
	}))
	if err != nil {
		panic(err)
	}
}
