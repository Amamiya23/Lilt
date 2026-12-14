//go:build !windows

package app

func processMemoryMB() (workingSetMB, privateMB float64, ok bool) {
	return 0, 0, false
}
