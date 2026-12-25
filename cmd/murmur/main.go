// Command murmur is the feed service of the Luminyra platform.
//
//	murmur -config murmur.toml        serve
//	murmur check -config murmur.toml  validate the configuration and exit
//	murmur user delete APP [ID...] [-yes] [-config murmur.toml]
//	                              find the users whom ward deleted without murmur
//	                              hearing of it, and with -yes delete what murmur
//	                              keeps of them
//	murmur import OLD.toml [-yes] [-config murmur.toml]
//	                              move the apps of a configuration file from
//	                              before they were in the database into it, once
//	murmur keygen                     print a new key for [secrets]
//	murmur version                    print the version
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/luminyra/murmur/internal/murmur"
	"github.com/luminyra/seal/safe"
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
	case "user":
		if len(args) < 2 || args[1] != "delete" {
			return srv.UsageError(errors.New("usage: murmur user delete APP [ID...] [-yes] [-config murmur.toml]"))
		}
		return murmur.DeleteUsers(ctx, args[2:], murmur.Options{Version: srv.Version(), Lookup: lookup}, stdout)
	case "import":
		return murmur.Import(ctx, args[1:], murmur.Options{Version: srv.Version(), Lookup: lookup}, stdout)
	case "keygen":
		_, err := fmt.Fprintln(stdout, safe.GenerateKey())
		return err
	case "version":
		_, err := fmt.Fprintln(stdout, srv.Version())
		return err
	}
	return murmur.Run(ctx, args, murmur.Options{Version: srv.Version(), Lookup: lookup})
}

func check(args []string, stdout io.Writer, lookup func(string) (string, bool)) error {
	if _, err := murmur.Load(args, lookup, stdout); err != nil {
		return err
	}
	_, err := fmt.Fprintln(stdout, "configuration ok")
	return err
}
