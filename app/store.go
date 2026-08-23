package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store holds every SQL query in the program. Handlers call these methods and
// never write SQL themselves, which keeps the database work in one file.
type Store struct {
	pool *pgxpool.Pool
}

// Postgres error codes worth reacting to. Checked through errors.As on a
// *pgconn.PgError rather than by matching the message text, which changes
// between server versions and locales.
const (
	pgUniqueViolation     = "23505"
	pgForeignKeyViolation = "23503"
)

// querier is the subset of pgx both *pgxpool.Pool and pgx.Tx satisfy. It lets
// the read helpers below run either on the pool directly or inside an open
// transaction, without duplicating their SQL.
// An interface in Go lists methods a type must have. Any type with these two
// methods satisfies it automatically -- there is no "implements" keyword.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ListVehicles returns every vehicle with its feature codes.
//
// One query, not one per vehicle. The codes are aggregated in SQL, so the cost
// does not grow with the number of vehicles the way a follow-up query each
// would. array_agg over a LEFT JOIN yields {NULL} rather than {} for a vehicle
// with no codes, hence array_remove.
func (s *Store) ListVehicles(ctx context.Context) ([]Vehicle, error) {
	// Query sends SQL and returns a cursor over the results. $1, $2 ... are
	// placeholders; values are sent separately from the SQL text, which is what
	// makes SQL injection impossible here.
	rows, err := s.pool.Query(ctx, `
		SELECT v.vin,
		       v.model,
		       v.software_version,
		       array_remove(array_agg(vfc.code ORDER BY vfc.code), NULL) AS feature_codes
		FROM vehicles v
		LEFT JOIN vehicle_feature_codes vfc ON vfc.vin = v.vin
		GROUP BY v.vin, v.model, v.software_version
		ORDER BY v.vin`)
	if err != nil {
		return nil, fmt.Errorf("list vehicles: %w", err)
	}
	defer rows.Close() // always release the cursor, even on an early return

	// Starts empty rather than nil so an empty table encodes as [] and not null.
	vehicles := []Vehicle{}
	for rows.Next() {
		var v Vehicle
		if err := rows.Scan(&v.VIN, &v.Model, &v.SoftwareVersion, &v.FeatureCodes); err != nil {
			return nil, fmt.Errorf("scan vehicle: %w", err)
		}
		vehicles = append(vehicles, v)
	}
	// rows.Err reports a failure that happened part-way through streaming;
	// without this check a truncated result set looks like a short one.
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list vehicles: %w", err)
	}

	return vehicles, nil
}

// VehicleExists reports whether a VIN is known. Used for the 404 when adding a
// vehicle to a campaign.
func (s *Store) VehicleExists(ctx context.Context, vin string) (bool, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM vehicles WHERE vin = $1)`, vin,
	).Scan(&exists); err != nil {
		return false, fmt.Errorf("check vehicle exists: %w", err)
	}
	return exists, nil
}

// UnknownFeatureCodes returns the codes that are not on any vehicle. An empty
// result means every supplied code is known.
//
// One round trip for the whole set: the codes are passed as an array, expanded
// with unnest, and each is tested against vehicle_feature_codes. Asking about
// vehicle_feature_codes rather than the feature_codes table is deliberate --
// the spec's rule is "exists on at least one vehicle", which is a stronger
// claim than "has been registered as a code".
func (s *Store) UnknownFeatureCodes(ctx context.Context, codes []string) ([]string, error) {
	if len(codes) == 0 {
		return nil, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT c
		FROM unnest($1::text[]) AS c
		WHERE NOT EXISTS (
		    SELECT 1 FROM vehicle_feature_codes vfc WHERE vfc.code = c
		)`, codes)
	if err != nil {
		return nil, fmt.Errorf("check feature codes: %w", err)
	}
	defer rows.Close()

	var unknown []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("scan feature code: %w", err)
		}
		unknown = append(unknown, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("check feature codes: %w", err)
	}

	return unknown, nil
}

// campaignColumns is shared by the list and single-row reads so the two cannot
// drift apart.
//
// The target codes and the assigned VINs come from correlated subqueries, not
// from two LEFT JOINs. Joining both at once would multiply the rows -- a
// campaign with 2 codes and 4 vehicles would produce 8 rows, and each array
// would come back with every value repeated. COALESCE is needed because
// array_agg over no rows returns NULL, and a campaign with no vehicles must
// still render as [].
const campaignColumns = `
	c.id,
	c.name,
	c.target_version,
	c.status,
	COALESCE((SELECT array_agg(t.code ORDER BY t.code)
	          FROM campaign_target_feature_codes t
	          WHERE t.campaign_id = c.id), '{}'::text[]) AS target_feature_codes,
	COALESCE((SELECT array_agg(cv.vin ORDER BY cv.vin)
	          FROM campaign_vehicles cv
	          WHERE cv.campaign_id = c.id), '{}'::text[]) AS vehicle_vins`

// ListCampaigns returns every campaign with its target codes and assigned VINs.
func (s *Store) ListCampaigns(ctx context.Context) ([]Campaign, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+campaignColumns+` FROM campaigns c ORDER BY c.created_at, c.id`)
	if err != nil {
		return nil, fmt.Errorf("list campaigns: %w", err)
	}
	defer rows.Close()

	campaigns := []Campaign{}
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, err
		}
		campaigns = append(campaigns, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list campaigns: %w", err)
	}

	return campaigns, nil
}

// GetCampaign returns one campaign, or errNotFound.
func (s *Store) GetCampaign(ctx context.Context, id string) (*Campaign, error) {
	return getCampaign(ctx, s.pool, id)
}

// getCampaign is the shared read, usable on the pool or inside a transaction.
func getCampaign(ctx context.Context, q querier, id string) (*Campaign, error) {
	c, err := scanCampaign(q.QueryRow(ctx,
		`SELECT `+campaignColumns+` FROM campaigns c WHERE c.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	return c, err
}

// scanCampaign reads one campaign row. pgx.Row and pgx.Rows both provide Scan,
// so the list and single-row paths share this.
func scanCampaign(row interface{ Scan(...any) error }) (*Campaign, error) {
	var c Campaign
	if err := row.Scan(&c.ID, &c.Name, &c.TargetVersion, &c.Status,
		&c.TargetFeatureCodes, &c.VehicleVINs); err != nil {
		return nil, err
	}
	return &c, nil
}

// CreateCampaign inserts the campaign, its target feature codes, and every
// vehicle carrying at least one of those codes.
//
// All of it happens in one transaction: a campaign must never end up stored
// without the vehicles its target codes selected.
func (s *Store) CreateCampaign(ctx context.Context, c Campaign) (*Campaign, error) {
	// A transaction groups statements so they all take effect or none do.
	// %w wraps the original error, so callers can still inspect it with
	// errors.Is / errors.As further up.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op once Commit has succeeded

	// Status is optional from the caller; the column default supplies DRAFT.
	if _, err := tx.Exec(ctx, `
		INSERT INTO campaigns (id, name, target_version, status)
		VALUES ($1, $2, $3, COALESCE(NULLIF($4, ''), 'DRAFT'))`,
		c.ID, c.Name, c.TargetVersion, c.Status); err != nil {
		if isPgError(err, pgUniqueViolation) {
			return nil, errAlreadyExists
		}
		return nil, fmt.Errorf("insert campaign: %w", err)
	}

	if len(c.TargetFeatureCodes) > 0 {
		// ON CONFLICT DO NOTHING means a repeated code in the request collapses
		// into a single target row instead of failing the insert.
		if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_target_feature_codes (campaign_id, code)
			SELECT $1, unnest($2::text[])
			ON CONFLICT DO NOTHING`, c.ID, c.TargetFeatureCodes); err != nil {
			return nil, fmt.Errorf("insert target feature codes: %w", err)
		}

		// The fan-out from codes to vehicles happens in the database. DISTINCT
		// collapses a vehicle that matches several of the target codes, so it
		// is assigned once; ON CONFLICT DO NOTHING covers the same vehicle
		// arriving twice for any other reason.
		if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_vehicles (campaign_id, vin)
			SELECT DISTINCT $1, vfc.vin
			FROM vehicle_feature_codes vfc
			WHERE vfc.code = ANY($2::text[])
			ON CONFLICT DO NOTHING`, c.ID, c.TargetFeatureCodes); err != nil {
			return nil, fmt.Errorf("assign vehicles by feature code: %w", err)
		}
	}

	// Read the finished campaign back inside the transaction, so what is
	// returned is exactly what was committed.
	created, err := getCampaign(ctx, tx, c.ID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}

	return created, nil
}

// AddVehicleToCampaign assigns one vehicle to a campaign.
//
// ON CONFLICT DO NOTHING makes a repeat call a no-op at the database level.
// That is safe even when two requests arrive at once, which a
// SELECT-then-INSERT is not: both could pass the check before either inserts.
func (s *Store) AddVehicleToCampaign(ctx context.Context, campaignID, vin string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO campaign_vehicles (campaign_id, vin)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING`, campaignID, vin)
	if err != nil {
		// The handler checks both exist first and returns a 404. This is the
		// backstop for the race where one is deleted in between.
		if isPgError(err, pgForeignKeyViolation) {
			return errNotFound
		}
		return fmt.Errorf("add vehicle to campaign: %w", err)
	}
	return nil
}

// UpdateCampaign applies a partial update and returns the campaign as it now
// stands, or errNotFound.
//
// A nil pointer means "leave this column alone". Passing them straight through
// to COALESCE(NULL, column) keeps the whole thing one static statement --
// building the SET clause dynamically from whichever fields were supplied
// would mean assembling SQL strings at runtime, which is both harder to read
// and the usual doorway to injection bugs.
func (s *Store) UpdateCampaign(ctx context.Context, id string, name, targetVersion, status *string) (*Campaign, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE campaigns
		SET name           = COALESCE($2, name),
		    target_version = COALESCE($3, target_version),
		    status         = COALESCE($4, status)
		WHERE id = $1`, id, name, targetVersion, status)
	if err != nil {
		return nil, fmt.Errorf("update campaign: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, errNotFound
	}

	return getCampaign(ctx, s.pool, id)
}

// DeleteCampaign removes a campaign, or returns errNotFound.
//
// No cleanup is needed for the target codes or the vehicle assignments: both
// tables declare ON DELETE CASCADE, so the database removes them. Doing it in
// application code would be three statements that could half-succeed.
func (s *Store) DeleteCampaign(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM campaigns WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete campaign: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	return nil
}

// RemoveVehicleFromCampaign unassigns one vehicle, or returns errNotFound when
// that vehicle was not assigned to that campaign in the first place.
//
// Only the assignment row goes; the vehicle itself is untouched.
func (s *Store) RemoveVehicleFromCampaign(ctx context.Context, campaignID, vin string) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM campaign_vehicles WHERE campaign_id = $1 AND vin = $2`,
		campaignID, vin)
	if err != nil {
		return fmt.Errorf("remove vehicle from campaign: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	return nil
}

// isPgError reports whether err is a Postgres error with the given SQLSTATE.
func isPgError(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
