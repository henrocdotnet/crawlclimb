// Command crawlclimb is a CLI for the Crawlbase API aimed at AI agents.
package main

import (
	"embed"
	"io/fs"
	"os"

	"github.com/henryrivera/crawlclimb/internal/cli"
)

//go:embed skills/crawlclimb
var skillTree embed.FS

// version is set at build time via -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	skill, err := fs.Sub(skillTree, "skills/crawlclimb")
	if err != nil {
		panic(err) // embed path is fixed at build time
	}
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, version, skill))
}
