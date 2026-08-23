package main

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store holds every SQL query in the program. Handlers call these methods and
// never write SQL themselves, which keeps the database work in one file.
type Store struct {
	pool *pgxpool.Pool
}

// ListVehicles returns every vehicle with its feature codes.
//
// TODO(phase 3): one query, not one per vehicle. Aggregate the codes with
// array_agg over a LEFT JOIN and a GROUP BY. Note that array_agg over a
// LEFT JOIN produces {NULL} rather than {} for a vehicle with no codes, so
// wrap it in array_remove(..., NULL).
func (s *Store) ListVehicles(ctx context.Context) ([]Vehicle, error) {
	panic("TODO: implement in phase 3")
}

// VehicleExists reports whether a VIN is known. Used for the 404 when adding a
// vehicle to a campaign.
//
// TODO(phase 3): SELECT EXISTS(SELECT 1 FROM vehicles WHERE vin = $1)
func (s *Store) VehicleExists(ctx context.Context, vin string) (bool, error) {
	panic("TODO: implement in phase 3")
}

// UnknownFeatureCodes returns the codes that are not on any vehicle. An empty
// result means every supplied code is known.
//
// TODO(phase 3): one round trip, using
// WHERE code = ANY($1) against feature_codes, then diff against the input.
func (s *Store) UnknownFeatureCodes(ctx context.Context, codes []string) ([]string, error) {
	panic("TODO: implement in phase 3")
}

// ListCampaigns returns every campaign with its target codes and assigned VINs.
//
// TODO(phase 3): same array_agg approach as ListVehicles, joining both
// campaign_target_feature_codes and campaign_vehicles.
func (s *Store) ListCampaigns(ctx context.Context) ([]Campaign, error) {
	panic("TODO: implement in phase 3")
}

// GetCampaign returns one campaign, or errNotFound.
//
// TODO(phase 3): pgx.ErrNoRows -> errNotFound.
func (s *Store) GetCampaign(ctx context.Context, id string) (*Campaign, error) {
	panic("TODO: implement in phase 3")
}

// CreateCampaign inserts the campaign, its target feature codes, and every
// vehicle carrying at least one of those codes.
//
// TODO(phase 3): do all of it in ONE transaction, so a failure part-way cannot
// leave a campaign with no vehicles. Assign the matched vehicles with
//
//	INSERT INTO campaign_vehicles (campaign_id, vin)
//	SELECT $1, DISTINCT vin FROM vehicle_feature_codes WHERE code = ANY($2)
//	ON CONFLICT DO NOTHING
//
// so the fan-out happens in the database. A duplicate id raises Postgres error
// 23505; detect it with errors.As on *pgconn.PgError, never by matching the
// error text, and return errAlreadyExists.
func (s *Store) CreateCampaign(ctx context.Context, c Campaign) (*Campaign, error) {
	panic("TODO: implement in phase 3")
}

// AddVehicleToCampaign assigns one vehicle to a campaign.
//
// TODO(phase 3): INSERT ... ON CONFLICT DO NOTHING. That makes a repeat call a
// no-op at the database level, which is safe even if two requests arrive at
// once -- a SELECT-then-INSERT is not.
func (s *Store) AddVehicleToCampaign(ctx context.Context, campaignID, vin string) error {
	panic("TODO: implement in phase 3")
}
