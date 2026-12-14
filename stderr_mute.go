//go:build linux

package main

import (
	"os"
	"syscall"
)

// quietCStderr mutes the C libraries' stderr only when they are noisy. The
// release build compiles woff2 without FONT_COMPRESSION_BIN, so it prints
// nothing, and keeping fd 2 open lets crash reports (Go fatal errors, C aborts)
// reach the caller. System woff2 packages built with CMake's default
// NOISY_LOGGING print a line per font, hence the mute in dynamic builds.
//
// The mute points fd 2 at /dev/null and returns a file on a copy of the
// original stderr for woffify's own diagnostics. It runs once before the
// workers start, so it is race-free.
func quietCStderr() *os.File {
	if !noisyCLibs {
		return os.Stderr
	}
	saved, err := syscall.Dup(2)
	if err != nil {
		return os.Stderr
	}
	devNull, err := syscall.Open(os.DevNull, syscall.O_WRONLY|syscall.O_CLOEXEC, 0)
	if err == nil {
		err = syscall.Dup3(devNull, 2, 0)
		syscall.Close(devNull)
	}
	if err != nil {
		syscall.Close(saved)
		return os.Stderr
	}
	return os.NewFile(uintptr(saved), "stderr")
}
