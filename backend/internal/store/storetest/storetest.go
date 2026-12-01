// Package storetest gives each test its own freshly migrated Postgres database.
//
// TEST_DATABASE_URL must point at the postgres-test instance. A missing or
// unreachable database fails the test; it never skips (CLAUDE.md invariant 8).
package storetest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/store"
)

// DB is a migrated, empty database that is dropped when the test ends.
type DB struct {
	Pool *pgxpool.Pool
	URL  string
}

// NewDB creates a database named test_<random>, applies migrations and
// registers cleanup that drops it.
func NewDB(t testing.TB) *DB {
	t.Helper()

	adminURL := os.Getenv("TEST_DATABASE_URL")
	if adminURL == "" {
		t.Fatal("TEST_DATABASE_URL is not set; start postgres-test (make verify or make test)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	defer admin.Close(context.Background())

	name := "test_" + randomSuffix(t)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}

	databaseURL := withDatabase(t, adminURL, name)
	t.Cleanup(func() { dropDatabase(t, adminURL, name) })

	if err := store.Migrate(ctx, databaseURL); err != nil {
		t.Fatalf("migrate %s: %v", name, err)
	}
	pool, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	t.Cleanup(pool.Close)

	return &DB{Pool: pool, URL: databaseURL}
}

func dropDatabase(t testing.TB, adminURL, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Errorf("connect to drop %s: %v", name, err)
		return
	}
	defer admin.Close(context.Background())
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
		t.Errorf("drop database %s: %v", name, err)
	}
}

func withDatabase(t testing.TB, rawURL, name string) string {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	parsed.Path = "/" + name
	return parsed.String()
}

func randomSuffix(t testing.TB) string {
	t.Helper()
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		t.Fatalf("random database name: %v", err)
	}
	return hex.EncodeToString(buffer)
}
