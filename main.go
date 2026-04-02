package main

import (
	"os"

	"github.com/evgenybalyakin/tokmon/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
