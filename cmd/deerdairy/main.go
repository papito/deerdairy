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
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/desktop"
	"github.com/papito/deerdairy/internal/web"
)

func main() { os.Exit(run(os.Args[1:], desktop.OpenBrowser)) }

func run(arguments []string, openBrowser func(address string) error) (code int) {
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
	noBrowser := flags.Bool("no-browser", false, "print addresses instead of opening the browser")
	if err := flags.Parse(arguments); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	} else if flags.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "deerdairy accepts only flags")
		flags.Usage()
		return 2
	}
	if *noBrowser {
		openBrowser = printAddress
	}

	// SIGHUP comes when the terminal is closed. On Windows, SIGTERM stands for closing the console, logout and shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	log := app.StartLog(level)
	go endSoonAfter(ctx.Done())
	fail := func(err error) int {
		slog.Error("cannot run", "error", err)
		fmt.Fprintln(os.Stderr, "Deer Dairy cannot run:", err)
		return 1
	}
	if folder == "" {
		var err error
		if folder, err = app.DefaultFolder(); err != nil {
			return fail(err)
		}
	}
	claim, err := app.ClaimFolderOrOpenTab(ctx, folder, web.AskForTab)
	if errors.Is(err, app.ErrTabOpened) {
		fmt.Fprintln(os.Stderr, "Deer Dairy is already running, and has opened a new tab.")
		return 0
	} else if err != nil {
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

	a, err := app.Start(folder, time.Now)
	if err != nil {
		return fail(err)
	}
	go endSoonAfter(a.Quitting())
	server, tabToken := web.New(a, openBrowser, time.Now)
	if err := a.Run(ctx, server, tabToken, server.OpenTab); err != nil {
		return fail(err)
	}
	return 0
}

// Quitting may take four seconds. quitLimit leaves a little of that for ending the process.
const quitLimit = 3600 * time.Millisecond

// endSoonAfter ends the process even if something hangs. The journal survives this as it survives a crash.
func endSoonAfter(quitting <-chan struct{}) {
	<-quitting
	time.Sleep(quitLimit)
	go slog.Error("ending the app by force, because it did not quit in time") // the log could be what hangs
	time.Sleep(100 * time.Millisecond)
	os.Exit(1)
}

// printAddress uses the standard output, because the token in the address must not get into the log.
func printAddress(address string) error {
	_, err := fmt.Println(address)
	return err
}
