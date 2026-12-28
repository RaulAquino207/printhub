package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
)

// addUser creates a user. There is no sign-up screen: users are created by
// whoever runs the server.
func addUser(ctx context.Context, dbPath, username string, stdin io.Reader, stdout io.Writer) error {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return fmt.Errorf("data dir: %w", err)
	}

	password, err := readPassword(stdin, stdout)
	if err != nil {
		return err
	}

	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	user, err := auth.NewService(db).Register(ctx, username, password)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "user %q created\n", user.Username)
	return nil
}

// readPassword asks twice without echo on a terminal, or reads one line from
// stdin otherwise (e.g. `echo "$PASSWORD" | printhub-api user add raul`).
func readPassword(stdin io.Reader, stdout io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(stdout, "Password: ")
		first, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stdout)
		if err != nil {
			return "", err
		}
		fmt.Fprint(stdout, "Repeat password: ")
		second, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stdout)
		if err != nil {
			return "", err
		}
		if string(first) != string(second) {
			return "", errors.New("passwords do not match")
		}
		return string(first), nil
	}

	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
