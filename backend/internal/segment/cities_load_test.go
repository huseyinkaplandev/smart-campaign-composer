package segment

// Tests for how LoadCities reads the city list: byte order whatever the
// column collation is, and inside a read-only transaction with the statement
// timeout (slice D3).

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/store/storetest"
)

func insertUserInCity(t *testing.T, pool *pgxpool.Pool, city string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO users (first_name, last_name, city) VALUES ('Test', 'User', $1)`, city); err != nil {
		t.Fatalf("insert %q: %v", city, err)
	}
}

func TestLoadCitiesUsesByteOrderWhenColumnCollationIsNot(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)

	if _, err := database.Pool.Exec(ctx,
		`ALTER TABLE users ALTER COLUMN city TYPE text COLLATE "und-x-icu"`); err != nil {
		t.Fatalf("change the column collation: %v", err)
	}
	inserted := []string{"a", "B", "Z", "i", "İzmir", "ızmit", "Ankara", "a"}
	for _, city := range inserted {
		insertUserInCity(t, database.Pool, city)
	}

	wantByteOrder := slices.Compact(slices.Sorted(slices.Values(inserted)))
	literal := []string{"Ankara", "B", "Z", "a", "i", "İzmir", "ızmit"}
	if !slices.Equal(wantByteOrder, literal) {
		t.Fatalf("test data is inconsistent: sorted %q, literal %q", wantByteOrder, literal)
	}

	rows, err := database.Pool.Query(ctx, `SELECT DISTINCT city FROM users ORDER BY city`)
	if err != nil {
		t.Fatalf("column order query: %v", err)
	}
	columnOrder, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("column order rows: %v", err)
	}
	if slices.Equal(columnOrder, wantByteOrder) {
		t.Fatalf("the column's own order %q equals byte order; the collation did not change the order "+
			"and this test proves nothing", columnOrder)
	}

	got, err := LoadCities(ctx, database.Pool)
	if err != nil {
		t.Fatalf("LoadCities: %v", err)
	}
	if !slices.Equal(got, wantByteOrder) {
		t.Fatalf("cities = %q, want byte order %q (column order was %q)", got, wantByteOrder, columnOrder)
	}
}

func TestLoadCitiesRunsInReadOnlyTransactionWithTimeout(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)
	for _, city := range []string{"Ankara", "İzmir"} {
		insertUserInCity(t, database.Pool, city)
	}

	config, err := pgxpool.ParseConfig(database.URL)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	recorder := &statementRecorder{}
	config.ConnConfig.Tracer = recorder
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("open traced pool: %v", err)
	}
	t.Cleanup(pool.Close)

	got, err := LoadCities(ctx, pool)
	if err != nil {
		t.Fatalf("LoadCities: %v", err)
	}
	if want := []string{"Ankara", "İzmir"}; !slices.Equal(got, want) {
		t.Fatalf("cities = %q, want %q", got, want)
	}

	statements := recorder.statements()
	if len(statements) != 4 ||
		!strings.Contains(strings.ToLower(statements[0]), "read only") ||
		statements[1] != statementTimeoutSQL ||
		!strings.Contains(strings.ToLower(statements[2]), "city") ||
		statements[3] != "commit" {
		t.Fatalf("statements = %q, want begin read only, statement timeout, city query, commit", statements)
	}
}
