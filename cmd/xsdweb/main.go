// Package main serves the browser validator site on a local address, or writes
// it to a directory for publication.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
)

const (
	defaultAddress = "127.0.0.1:8765"
	addressFlag    = "addr"
)

type commandOptions struct {
	address string
	dir     string
	publish string
}

func main() {
	options, err := parseCommandOptions(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		os.Exit(2)
	}
	if err := command(options); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func parseCommandOptions(args []string, output io.Writer) (commandOptions, error) {
	flags := flag.NewFlagSet("xsdweb", flag.ContinueOnError)
	flags.SetOutput(output)
	options := commandOptions{}
	flags.StringVar(&options.address, addressFlag, defaultAddress, "listen address; refused with -publish, which does not listen")
	flags.StringVar(&options.dir, "dir", "web", "directory holding the built site")
	flags.StringVar(&options.publish, "publish", "", "write the site to this new directory instead of serving it")
	if err := flags.Parse(args); err != nil {
		return commandOptions{}, err
	}
	if options.publish != "" && flagIsSet(flags, addressFlag) {
		conflict := fmt.Errorf("-%s does not apply with -publish, which does not listen", addressFlag)
		_, printErr := fmt.Fprintln(output, conflict)
		return commandOptions{}, errors.Join(conflict, printErr)
	}
	return options, nil
}

func flagIsSet(flags *flag.FlagSet, name string) bool {
	set := false
	flags.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

func command(options commandOptions) error {
	if options.publish != "" {
		return publish(options.dir, options.publish)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, options.address, options.dir)
}
