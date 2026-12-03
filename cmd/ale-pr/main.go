package main

import (
	"os"

	"github.com/lehtaku/ale-pr/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
