package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/RaulAquino207/printhub/apps/api/internal/store"
	"github.com/RaulAquino207/printhub/apps/api/internal/worker"
)

const usage = `usage:
  printhub-api                 run the API server
  printhub-api backup <file>   copy the database to a new file
  printhub-api restore <file>  replace the database with a backup (stop the server first)
  printhub-api reset-account   delete the account and its sessions, to create it again`

// runCommand handles the command-line subcommands.
func runCommand(args []string, stdout io.Writer) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	ctx := context.Background()
	dbPath := filepath.Join(cfg.dataDir, "printhub.db")

	switch {
	case len(args) == 2 && args[0] == "backup":
		return backup(ctx, dbPath, args[1], stdout)
	case len(args) == 2 && args[0] == "restore":
		return restore(ctx, dbPath, args[1], stdout)
	case len(args) == 1 && args[0] == "reset-account":
		return resetAccount(ctx, dbPath, stdout)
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

// resetAccount deletes the account, for a forgotten password. The running API
// keeps first access closed until it restarts.
func resetAccount(ctx context.Context, dbPath string, stdout io.Writer) error {
	// store.Open would create an empty database in a mistyped data dir.
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("nothing to reset: %w", err)
	}
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	users, sessions, err := db.ResetAccount(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "deleted %d account(s) and %d session(s); the print history was kept\n", users, sessions)
	fmt.Fprintln(stdout, "restart the API to open first access with a new setup code")
	return nil
}
