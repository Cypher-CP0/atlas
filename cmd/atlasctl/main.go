package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/Cypher-CP0/atlas/internal/diff"
	"github.com/Cypher-CP0/atlas/internal/export"
	"github.com/Cypher-CP0/atlas/internal/inventory"
	"github.com/Cypher-CP0/atlas/internal/store"
)

const help = `Atlas offline asset inventory

Usage:
  atlasctl sample
  atlasctl import --file snapshot.json [--db atlas.sqlite]
  atlasctl status [--program name] [--db atlas.sqlite]
  atlasctl doctor [--db atlas.sqlite] [--port 8080] [--timeout 30s]
  atlasctl history --program name --asset id [--run id] [--db atlas.sqlite]
  atlasctl diff --program name [--run id] [--against id | --last 24h] [--db atlas.sqlite]
  atlasctl map --program name [--run id] [--format json|mermaid|graphml|svg|html] [--db atlas.sqlite]

atlasctl sample prints a synthetic inventory you can use as a model. Import accepts
a complete snapshot, with stable node IDs across runs for the same program.
Use --file - to import from stdin. A run ID of 0 selects the latest inventory.
The --last duration is measured back from the selected snapshot's import time.
Doctor checks database integrity and schema. Supply --port to check the local dashboard.
`

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "atlasctl:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := io.WriteString(stdout, help)
		return err
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(flags.Output(), help) }
	flags.SetOutput(io.Discard)
	var path, file, program, asset, format string
	var against, last string
	var id int64
	var port int
	var timeout time.Duration
	if command != "sample" {
		flags.StringVar(&path, "db", "atlas.sqlite", "SQLite database path")
	}
	switch command {
	case "sample":
	case "import":
		flags.StringVar(&file, "file", "", "inventory JSON file or - for stdin")
	case "status":
		flags.StringVar(&program, "program", "", "program identifier")
	case "doctor":
		flags.IntVar(&port, "port", 0, "loopback dashboard port (0 skips the dashboard check)")
		flags.DurationVar(&timeout, "timeout", 30*time.Second, "total time allowed for checks")
	case "diff", "map", "history":
		flags.StringVar(&program, "program", "", "program identifier")
		flags.Int64Var(&id, "run", 0, "run ID, or 0 for latest")
		switch command {
		case "map":
			flags.StringVar(&format, "format", "json", "json, mermaid, graphml, svg or html")
		case "history":
			flags.StringVar(&asset, "asset", "", "stable asset identifier")
		case "diff":
			flags.StringVar(&against, "against", "", "compare with an earlier snapshot ID")
			flags.StringVar(&last, "last", "", "compare across a duration such as 24h")
		}
	default:
		return fmt.Errorf("unknown command %q (see atlasctl help)", command)
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err := io.WriteString(stdout, help)
			return err
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if command == "sample" {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(inventory.Sample())
	}
	if command == "doctor" {
		return doctor(ctx, path, port, timeout, stdout)
	}
	if command == "import" && file == "" {
		return errors.New("--file is required")
	}
	if (program != "" || command == "diff" || command == "map" || command == "history") && !inventory.ValidID(program) {
		return errors.New("--program must be a valid program identifier")
	}
	if command == "history" && !inventory.ValidID(asset) {
		return errors.New("--asset must be a valid asset identifier")
	}
	if id < 0 {
		return errors.New("--run must be zero or a positive integer")
	}
	if command == "map" && export.MediaType(format) == "" {
		return fmt.Errorf("unknown export format %q", format)
	}
	baseline, err := diff.ParseBaseline(against, last)
	if err != nil {
		return err
	}
	var snapshot inventory.Snapshot
	if command == "import" {
		var err error
		snapshot, err = readInventory(file, stdin)
		if err != nil {
			return err
		}
	}
	db, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	defer db.Close()
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	switch command {
	case "import":
		run, err := db.Save(ctx, snapshot)
		if err != nil {
			return err
		}
		return encoder.Encode(run)
	case "status":
		if program == "" {
			programs, err := db.Programs(ctx)
			if err != nil {
				return err
			}
			return encoder.Encode(programs)
		}
		runs, err := db.Runs(ctx, program, 0, 200)
		if err != nil {
			return err
		}
		return encoder.Encode(runs)
	case "diff":
		report, err := diff.Load(ctx, db, program, id, baseline)
		if err != nil {
			return err
		}
		return encoder.Encode(report)
	case "history":
		history, err := db.History(ctx, program, id, asset)
		if err != nil {
			return err
		}
		return encoder.Encode(history)
	case "map":
		_, snapshot, err := db.Load(ctx, program, id)
		if err != nil {
			return err
		}
		return export.Write(stdout, snapshot, format)
	default:
		return errors.New("unknown command")
	}
}

func readInventory(path string, stdin io.Reader) (inventory.Snapshot, error) {
	if path == "-" {
		return inventory.Decode(stdin)
	}
	file, err := os.Open(path)
	if err != nil {
		return inventory.Snapshot{}, err
	}
	defer file.Close()
	return inventory.Decode(file)
}
