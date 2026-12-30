// Command mcp-agent provisions dedicated MCP accounts without granting web login.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"syscall"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func main() { os.Exit(commandExitCode()) }

func commandExitCode() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func run(ctx context.Context, args []string, out, stderr io.Writer) (resultErr error) {
	if len(args) == 0 || args[0] != "create" && args[0] != "rotate" && args[0] != "revoke" {
		return errors.New("usage: mcp-agent create|rotate|revoke -login <login> (create/rotate: -token-file <new-file>)")
	}
	action := args[0]
	flags := flag.NewFlagSet("mcp-agent "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	login := flags.String("login", "", "dedicated account login (exact lowercase name)")
	var path, display string
	var ttl time.Duration
	if action != "revoke" {
		flags.StringVar(&path, "token-file", "", "new private file for the bearer; existing paths are rejected")
		flags.DurationVar(&ttl, "ttl", 7*24*time.Hour, "lifetime from 1m to 2160h in whole seconds")
	}
	if action == "create" {
		flags.StringVar(&display, "display-name", "", "optional display name shown with the account")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *login == "" || action != "revoke" && path == "" {
		return errors.New("provide an exact -login and, for create/rotate, a new -token-file")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("set DATABASE_URL explicitly; no database is selected by default")
	}
	u, err := user.Current()
	if err != nil || u.Uid == "" {
		return errors.New("cannot establish the local operator identity")
	}
	actor := store.Actor{Type: db.ActorTypeHuman, ID: "local-operator:" + u.Uid}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		return errors.New("cannot connect to the configured PostgreSQL database")
	}
	defer st.Close()
	// Migrations are applied by the server, not implicitly by a credential command.
	if action == "revoke" {
		changed, err := auth.RevokeMCPAgent(ctx, st, actor, *login)
		if err != nil {
			return operatorError(err)
		}
		if changed {
			_, err = fmt.Fprintln(out, "MCP credential revoked.")
		} else {
			_, err = fmt.Fprintln(out, "MCP credential was already revoked.")
		}
		return err
	}

	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return errors.New("open a precreated private directory for the token file")
	}
	defer func() {
		if err := dir.Close(); err != nil {
			// The token file and parent directory are explicitly synced before the grant commits.
			if _, writeErr := fmt.Fprintln(stderr, "warning: could not close the token directory"); writeErr != nil {
				resultErr = errors.Join(resultErr, errors.New("could not report token-directory close failure"))
			}
		}
	}()
	parent, err := dir.Stat()
	if err != nil || !parent.IsDir() || parent.Mode().Perm()&0022 != 0 {
		return errors.New("the token directory must not be writable by group or others")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("cannot create the new private token file; no credential was changed")
	}
	created, statErr := f.Stat()
	if statErr != nil {
		_ = f.Close()
		return errors.New("cannot inspect the private token file; no credential was changed")
	}
	durable := false
	defer func() {
		_ = f.Close()
		if !durable {
			// Don't unlink a path that was replaced after we created the file.
			if info, err := os.Lstat(path); err == nil && os.SameFile(created, info) {
				_ = os.Remove(path)
			}
		}
	}()
	sink := func(token string) error {
		const message = "cannot persist the private token file"
		if _, err := f.WriteString(token + "\n"); err != nil {
			return errors.New(message)
		}
		if err := f.Sync(); err != nil {
			return errors.New(message)
		}
		if err := f.Close(); err != nil {
			return errors.New(message)
		}
		if err := dir.Sync(); err != nil {
			return errors.New(message)
		}
		durable = true
		return nil
	}
	var grant auth.MCPAgentGrant
	if action == "create" {
		grant, err = auth.CreateMCPAgent(ctx, st, actor, *login, display, ttl, sink)
	} else {
		grant, err = auth.RotateMCPAgent(ctx, st, actor, *login, ttl, sink)
	}
	if err != nil {
		if durable {
			return errors.New("could not confirm the database change; protect the token file and verify the account before retrying")
		}
		return operatorError(err)
	}
	_, err = fmt.Fprintf(out, "MCP credential for %s saved to the private file; expires %s.\n",
		grant.Principal.Login, grant.ExpiresAt.UTC().Format(time.RFC3339))
	return err
}

func operatorError(err error) error {
	switch {
	case errors.Is(err, auth.ErrMCPAccountInput):
		return errors.New("invalid input: login must be 1–64 lowercase letters, digits or ._- (start with a letter/digit); TTL is 1m–2160h in whole seconds")
	case errors.Is(err, auth.ErrMCPAccountExists), errors.Is(err, auth.ErrMCPAccountNotFound), errors.Is(err, auth.ErrMCPAccountDisabled):
		return err
	default:
		return errors.New("MCP credential operation failed; check the configured database, migration level and token-file permissions")
	}
}
