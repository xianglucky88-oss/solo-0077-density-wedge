package main

import (
	"fmt"
	"os"

	"local/density-wedge/internal/product"
	"local/density-wedge/internal/webkit"
)

func main() {
	// -accept：运行双药温对比四份指定验收工单（及分支变体）并打印可核对中间量。
	if len(os.Args) >= 2 && os.Args[1] == "-accept" {
		os.Exit(product.Acceptance(os.Stdout))
	}
	if err := webkit.Run(os.Args[1:], product.Routes()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
