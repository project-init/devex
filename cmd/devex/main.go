package main

import (
	"os"

	"github.com/project-init/devex/internal/root"
)

func main() {
	os.Exit(root.Execute())
}
