package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/khw315/jellyfin-rpc/internal/installer"
)

// maybeRunSubcommand dispatches install/update/uninstall subcommands if present.
// Returns (handled, exitCode).
func maybeRunSubcommand(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	sub := args[0]
	if sub != "install" && sub != "update" && sub != "uninstall" {
		return false, 0
	}

	info, err := installer.Detect()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return true, 1
	}
	dl := &installer.HTTPDownloader{Out: os.Stdout}
	svc := installer.NewServiceManager(info, dl, os.Stdout)
	wiz := installer.NewConfigWizard(os.Stdin, os.Stdout)
	mgr := installer.NewManager(info, dl, svc, wiz, os.Stdout)
	return dispatchSubcommand(args, mgr, os.Stderr)
}

func dispatchSubcommand(args []string, mgr *installer.Manager, stderr io.Writer) (bool, int) {
	switch args[0] {
	case "install":
		fs := flag.NewFlagSet("jellyfin-rpc install", flag.ContinueOnError)
		var opts installer.InstallOptions
		fs.BoolVar(&opts.Yes, "yes", false, "Non-interactive install (download example config if missing and enable service)")
		fs.BoolVar(&opts.Yes, "y", false, "Non-interactive install")
		fs.BoolVar(&opts.UseExistingConfig, "use-existing-config", false, "Reuse existing main.json without prompting")
		fs.BoolVar(&opts.NoService, "no-service", false, "Skip background service registration")
		fs.BoolVar(&opts.SkipDownload, "no-download", false, "Skip binary download/copy")
		fs.StringVar(&opts.Version, "version", "latest", "Release tag to install (default: latest)")
		_ = fs.Parse(args[1:])
		if err := mgr.Install(opts); err != nil {
			_, _ = fmt.Fprintf(stderr, "Install failed: %v\n", err)
			return true, 1
		}
		return true, 0

	case "update":
		fs := flag.NewFlagSet("jellyfin-rpc update", flag.ContinueOnError)
		var opts installer.UpdateOptions
		fs.StringVar(&opts.Version, "version", "latest", "Release tag to download (default: latest)")
		fs.BoolVar(&opts.NoService, "no-service", false, "Do not restart existing background service")
		_ = fs.Parse(args[1:])
		if err := mgr.Update(opts); err != nil {
			_, _ = fmt.Fprintf(stderr, "Update failed: %v\n", err)
			return true, 1
		}
		return true, 0

	case "uninstall":
		fs := flag.NewFlagSet("jellyfin-rpc uninstall", flag.ContinueOnError)
		var purge bool
		fs.BoolVar(&purge, "purge", false, "Also delete config directory (main.json & urls.json)")
		_ = fs.Parse(args[1:])
		if err := mgr.Uninstall(purge); err != nil {
			_, _ = fmt.Fprintf(stderr, "Uninstall failed: %v\n", err)
			return true, 1
		}
		return true, 0
	}
	return false, 0
}
