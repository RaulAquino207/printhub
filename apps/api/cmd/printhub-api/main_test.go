package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
)

func TestLoadConfigCORSOrigins(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    []string
		wantErr bool
	}{
		{name: "default", value: "", want: []string{"http://localhost:3000"}},
		{name: "list with spaces and blanks", value: " http://a.test , ,http://b.test", want: []string{"http://a.test", "http://b.test"}},
		{name: "wildcard rejected", value: "http://a.test,*", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// t.Setenv restores the previous value when the test ends.
			t.Setenv("PRINTHUB_CORS_ALLOWED_ORIGINS", tt.value)

			cfg, err := loadConfig()

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(cfg.corsOrigins, tt.want) {
				t.Errorf("corsOrigins = %v, want %v", cfg.corsOrigins, tt.want)
			}
		})
	}
}

func TestLoadConfigMaxUpload(t *testing.T) {
	t.Setenv("PRINTHUB_MAX_UPLOAD_MB", "")
	cfg, err := loadConfig()
	if err != nil || cfg.maxUploadBytes != 50<<20 {
		t.Errorf("default = %d, %v; want 50 MiB", cfg.maxUploadBytes, err)
	}

	for _, bad := range []string{"0", "-1", "lots"} {
		t.Setenv("PRINTHUB_MAX_UPLOAD_MB", bad)
		if _, err := loadConfig(); err == nil {
			t.Errorf("PRINTHUB_MAX_UPLOAD_MB=%q: want an error", bad)
		}
	}
}

// openData opens the database the commands use.
func openData(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(os.Getenv("PRINTHUB_DATA_DIR"), "printhub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func addAccount(t *testing.T, username string) {
	t.Helper()
	db := openData(t)
	defer db.Close()
	now := time.Now()
	if _, err := db.CreateFirstAccount(context.Background(), username, "hash", "token", now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// The setup code is the only way in, so no log level may hide it.
func TestStartupShowsTheSetupCodeOnlyWithoutAnAccount(t *testing.T) {
	t.Setenv("PRINTHUB_DATA_DIR", t.TempDir())
	t.Setenv("PRINTHUB_API_ADDR", "localhost:-1") // startup ends when it cannot listen
	start := func(level slog.Level) string {
		t.Helper()
		var out bytes.Buffer
		logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: level}))
		if err := run(logger, &out); err == nil || !strings.Contains(err.Error(), "listen") {
			t.Fatalf("run = %v, want only the listen error", err)
		}
		return out.String()
	}

	line := regexp.MustCompile(`^no account yet: .* setup_code=[0-9a-f]{32}\n$`)
	for _, level := range []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError} {
		if out := start(level); !line.MatchString(out) {
			t.Errorf("%v without an account: output = %q, want the setup code once", level, out)
		}
	}
	addAccount(t, "maria")
	if out := start(slog.LevelDebug); out != "" {
		t.Errorf("with an account: output = %q, want nothing", out)
	}
}

// The API must start with the print server off, and before it is configured.
func TestStartupDoesNotNeedThePrintServer(t *testing.T) {
	t.Setenv("PRINTHUB_DATA_DIR", t.TempDir())
	t.Setenv("PRINTHUB_API_ADDR", "localhost:-1") // startup ends when it cannot listen
	t.Setenv("PRINTHUB_PRINTING_PROVIDER", "cups")
	start := func() {
		t.Helper()
		if err := run(slog.New(slog.DiscardHandler), io.Discard); err == nil || !strings.Contains(err.Error(), "listen") {
			t.Fatalf("run = %v, want only the listen error", err)
		}
	}

	start()
	db := openData(t)
	ctx, now := context.Background(), time.Now()
	if err := db.SetPrintServerURL(ctx, "http://localhost:1", now); err != nil { // nothing listens there
		t.Fatal(err)
	}
	if err := db.CreatePrinter(ctx, "p", "Office", "laser", now); err != nil {
		t.Fatal(err)
	}
	db.Close()
	start()
}

func TestUnknownCommandShowsTheUsage(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"backup"}, {"reset-account", "maria"}} {
		if err := runCommand(args, io.Discard); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("%v: err = %v, want the usage text", args, err)
		}
	}
}

func TestResetAccountCommand(t *testing.T) {
	t.Setenv("PRINTHUB_DATA_DIR", t.TempDir())
	addAccount(t, "maria")
	running := openData(t) // the API may be running

	for _, want := range []string{"deleted 1 account(s) and 1 session(s)", "deleted 0 account(s) and 0 session(s)"} {
		var out strings.Builder
		if err := runCommand([]string{"reset-account"}, &out); err != nil {
			t.Fatalf("reset-account: %v", err)
		}
		if !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "restart the API") {
			t.Errorf("output = %q, want %q and the restart notice", out.String(), want)
		}
	}
	if has, err := running.HasUsers(context.Background()); err != nil || has {
		t.Errorf("HasUsers = %v, %v; want no account", has, err)
	}
}

func TestResetAccountDoesNotInventADatabase(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mistyped")
	t.Setenv("PRINTHUB_DATA_DIR", dir)

	if err := runCommand([]string{"reset-account"}, io.Discard); err == nil {
		t.Error("reset-account succeeded without a database")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("reset-account created %s", dir)
	}
}

func TestBackupAndRestoreCommands(t *testing.T) {
	t.Setenv("PRINTHUB_DATA_DIR", filepath.Join(t.TempDir(), "with space"))
	if err := os.Mkdir(os.Getenv("PRINTHUB_DATA_DIR"), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "my backup.db")
	var out strings.Builder
	run := func(args ...string) {
		t.Helper()
		if err := runCommand(args, &out); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}

	addAccount(t, "maria")
	run("backup", file)
	run("reset-account")
	addAccount(t, "ana")
	run("restore", file)
	if !strings.Contains(out.String(), "your previous data is in ") {
		t.Errorf("output = %q", out.String())
	}

	// The backup has maria and not ana.
	db := openData(t)
	if _, _, err := db.UserByName(context.Background(), "maria"); err != nil {
		t.Errorf("the restore lost the account: %v", err)
	}
	if _, _, err := db.UserByName(context.Background(), "ana"); !errors.Is(err, auth.ErrNotFound) {
		t.Errorf("ana: err = %v, want ErrNotFound: the restore kept newer data", err)
	}
}

func TestLoadConfigProvider(t *testing.T) {
	for provider, wantErr := range map[string]bool{"": false, "mock": false, "cups": false, "lpr": true} {
		t.Setenv("PRINTHUB_PRINTING_PROVIDER", provider)
		if _, err := loadConfig(); (err != nil) != wantErr {
			t.Errorf("provider=%q: err = %v, wantErr %v", provider, err, wantErr)
		}
	}
}
