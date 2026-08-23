package main

import "errors"

// These structs are both the database rows and the JSON sent to clients.
// Keeping one set of types (instead of separate internal and wire types) means
// less code to follow; the trade-off is that renaming a JSON field here also
// changes the API, so the tags are part of the contract.

// Vehicle is one vehicle and the feature codes installed on it.
type Vehicle struct {
	VIN             string   `json:"vin"`
	Model           string   `json:"model"`
	SoftwareVersion string   `json:"software_version"`
	FeatureCodes    []string `json:"feature_codes"`
}

// Campaign is one OTA update campaign.
type Campaign struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	TargetVersion      string   `json:"target_version"`
	Status             string   `json:"status"`
	TargetFeatureCodes []string `json:"target_feature_codes"`
	VehicleVINs        []string `json:"vehicle_vins"`
}

// createCampaignRequest is the POST /campaigns body.
//
// The fields are pointers so a missing field and an empty string are
// distinguishable: {"name": ""} is an empty value to reject, while no "name"
// key at all is a missing field. A plain string collapses both into "".
type createCampaignRequest struct {
	ID                 *string   `json:"id"`
	Name               *string   `json:"name"`
	TargetVersion      *string   `json:"target_version"`
	TargetFeatureCodes *[]string `json:"target_feature_codes"`
}

// addVehicleRequest is the POST /campaigns/{id}/vehicles body.
type addVehicleRequest struct {
	VIN *string `json:"vin"`
}

// updateCampaignRequest is the PATCH /campaigns/{id} body.
//
// PATCH is a partial update: a field that is absent is left alone, which is
// exactly what a nil pointer means here. Note what is NOT in this struct --
// `id` and `target_feature_codes`. Because the decoder rejects unknown fields,
// sending either one is reported as an error rather than silently ignored:
//
//   - id identifies the campaign and is part of the URL, so changing it would
//     mean creating a different campaign.
//   - re-targeting after creation is a real product question (do vehicles
//     matched by a removed code stay assigned, or get pulled out?) and is left
//     out rather than answered by accident.
type updateCampaignRequest struct {
	Name          *string `json:"name"`
	TargetVersion *string `json:"target_version"`
	Status        *string `json:"status"`
}

// Campaign lifecycle. A campaign is drafted, then activated when it is ready
// to ship. These match the CHECK constraint on campaigns.status.
const (
	statusDraft  = "DRAFT"
	statusActive = "ACTIVE"
)

// errorResponse is the shape every failed request returns, so a client can
// parse one structure no matter which endpoint failed.
type errorResponse struct {
	Error string `json:"error"`
}

// The store returns these; the handlers turn them into status codes. Defining
// them once means the mapping lives in one place instead of being re-decided
// in each handler.
var (
	errNotFound      = errors.New("not found")      // -> 404
	errAlreadyExists = errors.New("already exists") // -> 409
)
