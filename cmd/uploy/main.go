// Command uploy deploys web projects safely: plan first, then apply.
package main

import (
	"os"

	"github.com/farjadtahir/uploy/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
