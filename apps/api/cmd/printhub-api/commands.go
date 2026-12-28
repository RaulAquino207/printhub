package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/RaulAquino207/printhub/apps/api/internal/store"
	"github.com/RaulAquino207/printhub/apps/api/internal/worker"
)

const usage = `usage:
  printhub-api                     run the API server
  printhub-api user add <username> create a user (password from the terminal or stdin)
  printhub-api backup <file>       copy the database to a new file
  printhub-api restore <file>      replace the database with a backup (stop the server first)`

// runCommand handles the command-line subcommands.
func runCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	ctx := context.Background()
	dbPath := filepath.Join(cfg.dataDir, "printhub.db")

	switch {
	case len(args) == 3 && args[0] == "user" && args[1] == "add":
		return addUser(ctx, dbPath, args[2], stdin, stdout)
	case len(args) == 2 && args[0] == "backup":
		return backup(ctx, dbPath, args[1], stdout)
	case len(args) == 2 && args[0] == "restore":
		return restore(ctx, dbPath, args[1], stdout)
	}
	return errors.New(usage)
}

func backup(ctx context.Context, dbPath, file string, stdout io.Writer) error {
	if err := store.Backup(ctx, dbPath, file); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "backup written to %s\n", file)
	return nil
}

func restore(ctx context.Context, dbPath, file string, stdout io.Writer) error {
	previousDir, err := store.Restore(ctx, file, dbPath, worker.ReasonInterrupted)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "restored %s\nyour previous data is in %s\n", file, previousDir)
	return nil
}
