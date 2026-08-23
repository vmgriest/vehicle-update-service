package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

// Loads data/vehicles.json into Postgres. Run with `go run ./app seed`.
//
// Seeding is a command rather than something the server does at startup: it is
// an operator action, and doing it on every boot would make the server refuse
// to start whenever the data file is missing.

// vehicleRecord matches one entry in data/vehicles.json.
type vehicleRecord struct {
	VIN             string   `json:"vin"`
	Model           string   `json:"model"`
	SoftwareVersion string   `json:"software_version"`
	FeatureCodes    []string `json:"feature_codes"`
}

// seedCounts is how many rows exist in each seeded table.
type seedCounts struct {
	featureCodes int
	vehicles     int
	pairs        int
}

// runSeed loads the vehicle fixtures. Safe to run as many times as you like:
// every insert carries an ON CONFLICT clause backed by a primary key in
// schema.sql, so a repeat run updates what changed and inserts nothing twice.
//
// Doing it that way rather than checking "does this row already exist?" first
// is both fewer round trips and correct under concurrency -- two seeds running
// at once cannot both pass a check and then both insert.
func runSeed() error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	path := env("SEED_FILE", "data/vehicles.json")
	vehicles, err := readVehicleFile(path)
	if err != nil {
		return err
	}
	if len(vehicles) == 0 {
		return fmt.Errorf("%s contains no vehicles", path)
	}

	// connectDB also applies schema.sql, so seeding a fresh database works
	// without having started the server first.
	pool, err := connectDB(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	// One transaction for the whole file: a fixture with a bad feature code
	// fails the CHECK constraint and leaves the database untouched, rather
	// than half-seeded.
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	// Deferred rollback is the standard Go transaction safety net: if anything
	// below returns early, the transaction is undone. Once Commit succeeds the
	// rollback does nothing. `_ =` explicitly discards the error to show it is
	// ignored on purpose.
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := countSeedRows(ctx, tx)
	if err != nil {
		return err
	}

	if err := insertSeedData(ctx, tx, vehicles); err != nil {
		return err
	}

	after, err := countSeedRows(ctx, tx)
	if err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	log.Printf("seeded from %s", path)
	log.Printf("  feature_codes          %4d total  (+%d new)", after.featureCodes, after.featureCodes-before.featureCodes)
	log.Printf("  vehicles               %4d total  (+%d new)", after.vehicles, after.vehicles-before.vehicles)
	log.Printf("  vehicle_feature_codes  %4d total  (+%d new)", after.pairs, after.pairs-before.pairs)
	return nil
}

// readVehicleFile reads and parses the seed file.
func readVehicleFile(path string) ([]vehicleRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read seed file (set SEED_FILE to override): %w", err)
	}

	var vehicles []vehicleRecord
	if err := json.Unmarshal(data, &vehicles); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return vehicles, nil
}

// insertSeedData writes the whole file in three statements.
//
// Each one passes its columns as arrays and expands them with unnest, so the
// number of round trips does not grow with the size of the file. Inserting row
// by row would be 25 vehicles + 500 pairs = 525 separate statements.
func insertSeedData(ctx context.Context, tx pgx.Tx, vehicles []vehicleRecord) error {
	vins, models, versions := make([]string, 0, len(vehicles)), make([]string, 0, len(vehicles)), make([]string, 0, len(vehicles))
	var pairVINs, pairCodes []string

	// A VIN repeated in the file would make the ON CONFLICT DO UPDATE below
	// fail ("cannot affect row a second time"), so keep only the last entry
	// for each VIN. Repeated feature codes need no such care: DO NOTHING is
	// happy to see the same pair twice in one statement.
	seenVIN := make(map[string]int, len(vehicles))
	deduped := make([]vehicleRecord, 0, len(vehicles))
	for _, v := range vehicles {
		if i, ok := seenVIN[v.VIN]; ok {
			deduped[i] = v
			continue
		}
		seenVIN[v.VIN] = len(deduped)
		deduped = append(deduped, v)
	}

	codeSet := make(map[string]struct{})
	for _, v := range deduped {
		vins = append(vins, v.VIN)
		models = append(models, v.Model)
		versions = append(versions, v.SoftwareVersion)

		for _, code := range v.FeatureCodes {
			codeSet[code] = struct{}{}
			pairVINs = append(pairVINs, v.VIN)
			pairCodes = append(pairCodes, code)
		}
	}

	codes := make([]string, 0, len(codeSet))
	for code := range codeSet {
		codes = append(codes, code)
	}

	// Feature codes first: the other two tables have foreign keys pointing at
	// this one. The CHECK constraint in schema.sql validates the format here,
	// so a malformed code in the file fails the whole seed.
	if _, err := tx.Exec(ctx, `
		INSERT INTO feature_codes (code)
		SELECT unnest($1::text[])
		ON CONFLICT (code) DO NOTHING`, codes); err != nil {
		return fmt.Errorf("insert feature codes: %w", err)
	}

	// DO UPDATE rather than DO NOTHING, so editing a vehicle's software
	// version in the fixture and re-seeding actually applies the change.
	if _, err := tx.Exec(ctx, `
		INSERT INTO vehicles (vin, model, software_version)
		SELECT * FROM unnest($1::text[], $2::text[], $3::text[])
		ON CONFLICT (vin) DO UPDATE
		SET model            = EXCLUDED.model,
		    software_version = EXCLUDED.software_version`,
		vins, models, versions); err != nil {
		return fmt.Errorf("insert vehicles: %w", err)
	}

	// The (vin, code) primary key makes this the idempotent part: a second run
	// collides on every row and inserts nothing.
	if _, err := tx.Exec(ctx, `
		INSERT INTO vehicle_feature_codes (vin, code)
		SELECT * FROM unnest($1::text[], $2::text[])
		ON CONFLICT DO NOTHING`, pairVINs, pairCodes); err != nil {
		return fmt.Errorf("insert vehicle feature codes: %w", err)
	}

	return nil
}

// countSeedRows counts all three tables in a single round trip.
func countSeedRows(ctx context.Context, tx pgx.Tx) (seedCounts, error) {
	var c seedCounts
	err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM feature_codes),
		       (SELECT count(*) FROM vehicles),
		       (SELECT count(*) FROM vehicle_feature_codes)`,
	).Scan(&c.featureCodes, &c.vehicles, &c.pairs)
	if err != nil {
		return c, fmt.Errorf("count rows: %w", err)
	}
	return c, nil
}
