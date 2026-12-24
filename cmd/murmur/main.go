// Command murmur is the feed service of the Luminyra platform.
//
//	murmur -config murmur.toml        serve
//	murmur check -config murmur.toml  validate the configuration and exit
//	murmur version                    print the version
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/luminyra/murmur/internal/murmur"
	"github.com/luminyra/srv"
)

func main() {
	srv.Main(func(ctx context.Context) error { return run(ctx, os.Args[1:], os.Stdout, nil) })
}

func run(ctx context.Context, args []string, stdout io.Writer, lookup func(string) (string, bool)) error {
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	switch command {
	case "check":
		return check(args[1:], stdout, lookup)
	case "version":
		_, err := fmt.Fprintln(stdout, srv.Version())
		return err
	}
	return murmur.Run(ctx, args, murmur.Options{Version: srv.Version(), Lookup: lookup})
}

func check(args []string, stdout io.Writer, lookup func(string) (string, bool)) error {
	cfg, err := murmur.Load(args, lookup, stdout)
	if err != nil {
		return err
	}
	if err := murmur.CheckFiles(cfg); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "configuration ok: %d apps\n", len(cfg.Apps))
	return err
}
