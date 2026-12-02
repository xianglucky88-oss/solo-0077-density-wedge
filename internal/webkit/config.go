package webkit

import (
	"flag"
	"fmt"
	"io"
	"net"
)

type config struct {
	address string
	check   string
}

func readConfig(args []string) (config, error) {
	var cfg config
	flags := flag.NewFlagSet("density-wedge", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&cfg.address, "addr", "127.0.0.1:8080", "监听地址")
	flags.StringVar(&cfg.check, "check", "", "检查指定生产工作流")
	if err := flags.Parse(args); err != nil {
		return cfg, err
	}
	if flags.NArg() != 0 {
		return cfg, fmt.Errorf("多余参数：%v", flags.Args())
	}
	if _, _, err := net.SplitHostPort(cfg.address); err != nil {
		return cfg, fmt.Errorf("监听地址无效：%w", err)
	}
	return cfg, nil
}
