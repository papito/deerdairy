// Command deerdairy is an encrypted journal that one person keeps on their own computer.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/settings"
)

func main() { os.Exit(run(os.Args[1:], untilStopped)) }

func untilStopped(ctx context.Context) { <-ctx.Done() }

// run returns the exit code. The context ends when the operating system asks the app to stop.
func run(arguments []string, work func(context.Context)) (code int) {
	var folder string
	var level slog.Level
	flags := flag.NewFlagSet("deerdairy", flag.ContinueOnError)
	flags.Func("data-dir", "keep the journal, settings and logs in this `folder`, and make it private to you", func(value string) error {
		if folder = value; folder == "" {
			return errors.New("the folder name is empty")
		}
		return nil
	})
	flags.TextVar(&level, "log-level", slog.LevelInfo, "log messages of this `level` and above: debug, info, warn or error")
	flags.Bool("no-browser", false, "do not open the browser")
	if err := flags.Parse(arguments); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	} else if flags.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "deerdairy accepts only flags")
		flags.Usage()
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := app.StartLog(level)
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "Deer Dairy cannot start:", err)
		return 1
	}
	if folder == "" {
		var err error
		if folder, err = app.DefaultFolder(); err != nil {
			return fail(err)
		}
	}
	claim, err := app.ClaimFolder(folder)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = claim.Close() }()
	if err := log.Open(filepath.Join(folder, "logs")); err != nil {
		fmt.Fprintln(os.Stderr, "Deer Dairy cannot write its log:", err)
	}
	defer func() { _ = log.Close() }()
	defer func() {
		// Go would print the value, which can contain content.
		if value := recover(); value != nil {
			app.LogPanic(value)
			fmt.Fprintln(os.Stderr, "Deer Dairy has crashed. See the log for details.")
			code = 2
		}
	}()

	settings.Open(folder)
	slog.Info("started")
	work(ctx)
	slog.Info("quit")
	return 0
}
