package main

import (
	"os"

	"github.com/wade6716/check-google-region/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
