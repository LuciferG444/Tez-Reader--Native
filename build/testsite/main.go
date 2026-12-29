// Testsite is a small stand-in for a website with novels, to try the app with.
// Start the app with TEZ_SITES=1 to let it read from this computer.
package main

import (
	"fmt"
	"net/http"
	"os"

	"tezreader/web/webtest"
)

func main() {
	s := webtest.New(30)
	http.Handle("/", s)
	http.HandleFunc("/more", func(w http.ResponseWriter, _ *http.Request) { // new chapters come out
		fmt.Fprintln(w, s.N.Add(5))
	})
	fmt.Println("http://127.0.0.1:8099/fiction/77/harbour-lights")
	if err := http.ListenAndServe("127.0.0.1:8099", nil); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
