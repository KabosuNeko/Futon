package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/KabosuNeko/Futon/internal/tui"
	"github.com/KabosuNeko/Futon/internal/updater"
)

var Version = "dev"

func main() {
	resume := false
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-v", "--version":
			fmt.Printf("futon %s\n", Version)
			return
		case "update", "--update", "self-update", "--self-update":
			runUpdateCLI(Version)
			return
		case "continue":
			resume = true
		case "-h", "--help", "help":
			fmt.Printf("futon %s\n\nUsage:\n  futon              Launch TUI reader\n  futon continue     Open the last manga you read\n  futon update       Check and install latest release (curl|bash install.sh)\n  futon --version    Print version\n", Version)
			return
		}
	}

	app := tui.NewAppModel(Version)
	if resume {
		var found bool
		var err error
		if app, found, err = app.ContinueReading(); err != nil {
			fmt.Fprintf(os.Stderr, "Reading history not loaded: %v\n", err)
			os.Exit(1)
		}
		if !found {
			fmt.Fprintln(os.Stderr, "No reading history yet: open a manga with futon first.")
			os.Exit(1)
		}
	}
	p := tea.NewProgram(app)
	// Closing the terminal window sends SIGHUP, which Bubble Tea does not
	// handle; quit cleanly so the history below still gets written.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		<-hup
		p.Quit()
	}()

	_, err := p.Run()
	// History is written 2s after the last page turn; quitting by kill,
	// SIGHUP or from another screen must not drop that last page.
	if err := storage.FlushHistory(); err != nil {
		fmt.Fprintf(os.Stderr, "Reading history not saved: %v\n", err)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runUpdateCLI(currentVersion string) {
	if update := updater.PackageUpdateCommand(); update != "" {
		fmt.Fprintf(os.Stderr, "This futon was installed as a package. Update it with your package manager, e.g. `%s`.\n", update)
		os.Exit(1)
	}
	ref := ""
	if currentVersion == "dev" {
		fmt.Println("Dev build: installing latest release...")
	} else {
		available, version, err := updater.CheckForUpdate(currentVersion)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Update check failed: %v\n", err)
			os.Exit(1)
		}
		if !available {
			fmt.Printf("Already up to date (%s)\n", currentVersion)
			return
		}
		fmt.Printf("New version %s available — installing...\n", version)
		ref = version
	}

	fmt.Println("Running install.sh...")
	c := updater.InstallScriptCommand(ref)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Update failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Update done. Restart futon to use the new version.")
}
