// Command peakpath is a self-hostable product analytics server (in progress).
package main

import (
	"fmt"

	"github.com/Striv11/peakpath/internal/store"
)

func main() {
	t := store.NewTable()
	fmt.Printf("peakpath: store ready (%d events). Server arrives on day 3.\n", t.Len())
}
