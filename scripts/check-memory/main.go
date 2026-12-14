// Command check-memory runs Lilt's native-window memory baseline probe to catch
// memory regressions across MyGo upgrades and rendering changes.
package main

import (
	"flag"
	"log"

	"lilt/internal/app"
)

func main() {
	heavy := flag.Bool("heavy", false, "load 64 covers including 24 oversized 1600x1600 covers")
	save := flag.String("save", "", "write JSON baseline snapshot to this path")
	compare := flag.String("compare", "", "compare against a previously saved JSON baseline")
	maxDelta := flag.Float64("max-delta", 0, "fail when a key idle/hidden/restored stage grows by more than this many MB")
	heapProf := flag.String("heap-profile", "", "write a Go heap pprof snapshot at the end of the run")
	flag.Parse()

	opts := app.MemoryProbeOptions{
		Heavy:       *heavy,
		SavePath:    *save,
		ComparePath: *compare,
		MaxDeltaMB:  *maxDelta,
		HeapProfile: *heapProf,
	}
	if err := app.RunMemoryProbe(opts); err != nil {
		log.Fatal(err)
	}
}
