// Command inout is the InOut terminal: its app, server and per-tab holders.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/server"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/version"
)

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "":
		err = runApp()
	case "keys":
		err = errors.New("keys isn't built yet")
	case "version":
		fmt.Println(version.Version)
	case "restart":
		err = restart()
	case "server":
		err = serve()
	case "hold":
		err = hold(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "inout:", err)
		os.Exit(1)
	}
}

// runApp runs the app window. Its log goes to a file: the window owns the terminal.
func runApp() error {
	if err := os.MkdirAll(paths.StateDir(), 0o700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(paths.AppLog(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	log.SetOutput(logFile)

	s, err := settings.Load(paths.Settings())
	notice := ""
	if err != nil {
		log.Printf("app: %v; using the default settings", err)
		notice = "The settings file couldn't be read, so the defaults are in use. See " + paths.AppLog() + "."
	}
	connect := func(ctx context.Context) (app.Server, error) {
		c, err := client.Connect(ctx)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	conn, err := connect(ctx)
	cancel()
	if err != nil {
		log.Printf("app: connecting: %v", err)
		return fmt.Errorf("couldn't reach the InOut server: %w", err)
	}
	home, _ := os.UserHomeDir()
	m := app.New(conn, app.Options{Settings: s, Connect: connect, Home: home, Notice: notice})
	_, err = tea.NewProgram(m).Run()
	return err
}

// restart asks a running server to restart, so it is replaced by the build
// now installed. Without a running server there is nothing to do.
func restart() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	running, err := client.Restart(ctx)
	if err != nil {
		return err
	}
	if !running {
		fmt.Println("No server is running, so there is nothing to restart.")
	}
	return nil
}

// serve runs the server until it is asked to restart or shut down. SIGINT
// and SIGTERM are a restart: the tabs' programs keep running.
func serve() error {
	s, err := settings.Load(paths.Settings())
	if err != nil {
		log.Printf("server: %v; using the default settings", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, paths.Socket(), s, version.Version)
}

// hold runs one tab's holder. It detaches from whatever started it so the tab
// outlives the server.
func hold(args []string) error {
	fs := flag.NewFlagSet("hold", flag.ContinueOnError)
	id := fs.String("id", "", "tab id")
	cols := fs.Int("cols", 80, "columns")
	rows := fs.Int("rows", 24, "rows")
	cwd := fs.String("cwd", "", "working folder")
	serverSocket := fs.String("server-socket", paths.Socket(), "server socket, given to the program as INOUT_SOCKET")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || fs.NArg() == 0 {
		return fmt.Errorf("hold needs --id and a program after --")
	}
	syscall.Setsid() // fails harmlessly if already a session leader
	// Catch SIGHUP rather than ignore it: an ignored signal stays ignored in the
	// program after exec, and Close relies on SIGHUP reaching it.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGHUP)
	socket := paths.HolderSocket(*id)
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	return holder.Run(holder.Options{
		ID: *id, Argv: fs.Args(), Cwd: *cwd, Env: os.Environ(),
		Cols: *cols, Rows: *rows,
		Socket: socket, ServerSocket: *serverSocket, ExitFile: paths.HolderExit(*id),
	})
}
