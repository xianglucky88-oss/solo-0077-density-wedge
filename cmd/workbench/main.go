package main

import (
	"fmt"
	"os"

	"local/density-wedge/internal/product"
	"local/density-wedge/internal/webkit"
)

func main() {
	if err := webkit.Run(os.Args[1:], product.Routes()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
