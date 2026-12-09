package main

import (
	"os"

	"github.com/crittylabs/critty/v3/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
