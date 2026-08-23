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
