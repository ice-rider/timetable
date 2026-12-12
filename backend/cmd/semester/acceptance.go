package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
)

func acceptanceDB(ctx context.Context) (*store.Store, func(), error) {
	dsn := os.Getenv("TIMETABLE_ACCEPTANCE_DATABASE_URL")
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") {
		return nil, nil, errors.New("TIMETABLE_ACCEPTANCE_DATABASE_URL must point to a local PostgreSQL server")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, nil, errors.New("cannot connect to local PostgreSQL")
	}
	name := fmt.Sprintf("tt_accept_%x", rand.Text())
	nameSQL := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+nameSQL); err != nil {
		conn.Close(ctx)
		return nil, nil, errors.New("cannot allocate an isolated acceptance database")
	}
	cleanup := func() {
		end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = conn.Exec(end, "DROP DATABASE "+nameSQL+" WITH (FORCE)")
		_ = conn.Close(end)
	}
	u.Path = "/" + name
	st, err := store.Open(ctx, u.String())
	if err != nil {
		cleanup()
		return nil, nil, errors.New("cannot open the acceptance database")
	}
	closeDB := func() { st.Close(); cleanup() }
	if err := st.Migrate(ctx); err != nil {
		closeDB()
		return nil, nil, errors.New("cannot migrate the acceptance database")
	}
	return st, closeDB, nil
}

func peakRSS() int64 {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0
	}
	return int64(usage.Maxrss)
}
