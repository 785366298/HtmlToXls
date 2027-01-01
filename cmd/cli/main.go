package main

import (
	"htmltoxls/internal/args"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	// Receive EPIPE like other write errors so stderr can still carry counts.
	signal.Ignore(syscall.SIGPIPE)
	code, message := args.Run(os.Args[1:], true)
	os.Exit(args.Report(code, message, true, os.Stdout, os.Stderr))
}
