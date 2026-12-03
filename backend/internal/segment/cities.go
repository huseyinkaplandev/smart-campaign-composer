package segment

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CodeUnknownCity marks a city value outside the allowed list. Parse does not
// report it; UnknownCities does (DECISIONS #54).
const CodeUnknownCity = "unknown_city"

// citiesSQL orders by byte value, so the order does not depend on the
// database locale.
const citiesSQL = `SELECT DISTINCT city COLLATE "C" AS city FROM users ORDER BY city`

// LoadCities returns the distinct cities of users in byte order
// (COLLATE "C"), so the order does not depend on the database locale.
func LoadCities(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	var cities []string
	err := readOnly(ctx, pool, func(tx pgx.Tx) error {
		var err error
		cities, err = queryCities(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(cities) == 0 {
		return nil, ErrNoCities
	}
	return cities, nil
}

func queryCities(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, citiesSQL)
	if err != nil {
		return nil, fmt.Errorf("load cities: %w", err)
	}
	cities, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("load cities: %w", err)
	}
	return cities, nil
}

// UnknownCities reports every city value in the rule that is not in allowed.
// Matching is exact: case and Unicode form are not folded.
func (r Rule) UnknownCities(allowed []string) []Error {
	if r.root == nil {
		return nil
	}
	return collectUnknownCities("$", r.root, allowed, nil)
}

func collectUnknownCities(path string, current node, allowed []string, found []Error) []Error {
	switch typed := current.(type) {
	case *group:
		childrenPath := childPath(path, typed.kind.key())
		for index, child := range typed.children {
			found = collectUnknownCities(indexPath(childrenPath, index), child, allowed, found)
		}
	case *attributeCondition:
		if typed.attribute != attributeCity {
			return found
		}
		for index, value := range typed.values {
			if slices.Contains(allowed, value) {
				continue
			}
			valuePath := childPath(path, "value")
			if !typed.operator.takesSingleValue() {
				valuePath = indexPath(childPath(path, "values"), index)
			}
			found = append(found, Error{Path: valuePath, Code: CodeUnknownCity,
				Message: "unknown city " + quoted(value) + "; use a city from the allowed list"})
		}
	}
	return found
}
