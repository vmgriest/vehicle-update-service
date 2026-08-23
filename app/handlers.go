package main

import "net/http"

// Server holds what the handlers need. One field today; a logger or config
// would go here too rather than becoming a package-level global.
type Server struct {
	store *Store
}

// GET /vehicles
//
// TODO(phase 5): call s.store.ListVehicles and write it as JSON.
func (s *Server) listVehicles(w http.ResponseWriter, r *http.Request) {
	panic("TODO: implement in phase 5")
}

// GET /campaigns
//
// TODO(phase 5)
func (s *Server) listCampaigns(w http.ResponseWriter, r *http.Request) {
	panic("TODO: implement in phase 5")
}

// GET /campaigns/{id}
//
// TODO(phase 5): r.PathValue("id"); errNotFound -> 404.
func (s *Server) getCampaign(w http.ResponseWriter, r *http.Request) {
	panic("TODO: implement in phase 5")
}

// POST /campaigns
//
// TODO(phase 5), in order:
//  1. decode the body;
//  2. validateNewCampaign -> 400 with the reason if it fails;
//  3. normalizeFeatureCodes to drop duplicates;
//  4. store.UnknownFeatureCodes -> 400 if any code is unknown, and create
//     nothing at all (the whole request is rejected, not just the bad code);
//  5. store.CreateCampaign -> 409 on errAlreadyExists;
//  6. 201 with the created campaign.
func (s *Server) createCampaign(w http.ResponseWriter, r *http.Request) {
	panic("TODO: implement in phase 5")
}

// POST /campaigns/{id}/vehicles
//
// TODO(phase 5): 404 if either the campaign or the vehicle is unknown. The
// vehicle does NOT have to match the campaign's target codes, and adding one
// that is already assigned succeeds without duplicating it.
func (s *Server) addVehicleToCampaign(w http.ResponseWriter, r *http.Request) {
	panic("TODO: implement in phase 5")
}

// writeJSON writes v with the given status code.
//
// TODO(phase 5)
func writeJSON(w http.ResponseWriter, status int, v any) {
	panic("TODO: implement in phase 5")
}

// writeError writes an errorResponse with the given status code.
//
// TODO(phase 5): keep internal detail out of the message on a 500 -- log the
// real error instead.
func writeError(w http.ResponseWriter, status int, message string) {
	panic("TODO: implement in phase 5")
}

// decodeJSON reads a JSON request body into dst.
//
// TODO(phase 5): use DisallowUnknownFields so a typo like "target_feature_code"
// is reported instead of silently ignored, and cap the body size with
// http.MaxBytesReader so a huge upload cannot exhaust memory.
func decodeJSON(r *http.Request, dst any) error {
	panic("TODO: implement in phase 5")
}
