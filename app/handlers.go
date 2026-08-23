package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

// Server holds what the handlers need. One field today; a logger or config
// would go here too rather than becoming a package-level global.
type Server struct {
	store *Store
}

// maxRequestBodyBytes caps how much of a request body is read. Without it a
// client can stream an unbounded body and exhaust the server's memory.
const maxRequestBodyBytes = 1 << 20 // 1 MiB

// Every handler has this same shape, which is what net/http requires:
// w is where the response is written, r holds the incoming request.
// `(s *Server)` before the name makes it a method on Server, so handlers reach
// the database through s.store rather than a global variable.
//
// GET /vehicles
func (s *Server) listVehicles(w http.ResponseWriter, r *http.Request) {
	vehicles, err := s.store.ListVehicles(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, vehicles)
}

// GET /campaigns
func (s *Server) listCampaigns(w http.ResponseWriter, r *http.Request) {
	campaigns, err := s.store.ListCampaigns(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, campaigns)
}

// GET /campaigns/{id}
func (s *Server) getCampaign(w http.ResponseWriter, r *http.Request) {
	campaign, err := s.store.GetCampaign(r.Context(), r.PathValue("id"))
	// errors.Is unwraps layers of wrapping to ask "is this ultimately that
	// error?" -- the reason errNotFound survives being wrapped by %w.
	switch {
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusNotFound, "campaign not found")
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, campaign)
	}
}

// POST /campaigns
//
// The order below is the whole point of this handler: the request is validated
// and every target feature code is confirmed to exist *before* anything is
// written. One unknown code rejects the entire request and creates nothing --
// no campaign row, no target codes, no assignments.
func (s *Server) createCampaign(w http.ResponseWriter, r *http.Request) {
	var req createCampaignRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if msg := validateNewCampaign(req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	// Duplicates collapse here, so a request repeating a code produces one
	// target row and one assignment.
	var codes []string
	if req.TargetFeatureCodes != nil {
		codes = normalizeFeatureCodes(*req.TargetFeatureCodes)
	}

	ctx := r.Context()

	if len(codes) > 0 {
		unknown, err := s.store.UnknownFeatureCodes(ctx, codes)
		if err != nil {
			serverError(w, err)
			return
		}
		if len(unknown) > 0 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf(
				"unknown feature codes (not present on any vehicle): %s",
				strings.Join(unknown, ", ")))
			return
		}
	}

	// Trimmed so that "c1" and "c1 " cannot become two different campaigns.
	id := strings.TrimSpace(*req.ID)

	campaign, err := s.store.CreateCampaign(ctx, Campaign{
		ID:                 id,
		Name:               strings.TrimSpace(*req.Name),
		TargetVersion:      strings.TrimSpace(*req.TargetVersion),
		TargetFeatureCodes: codes,
	})
	switch {
	case errors.Is(err, errAlreadyExists):
		writeError(w, http.StatusConflict, fmt.Sprintf("campaign %q already exists", id))
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusCreated, campaign)
	}
}

// POST /campaigns/{id}/vehicles
//
// The vehicle does not have to match the campaign's target feature codes, and
// adding one that is already assigned succeeds without duplicating it.
func (s *Server) addVehicleToCampaign(w http.ResponseWriter, r *http.Request) {
	campaignID := r.PathValue("id")

	var req addVehicleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := requiredString("vin", req.VIN); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	vin := strings.TrimSpace(*req.VIN)

	ctx := r.Context()

	// Both 404s are checked up front so the client is told which one is
	// missing, rather than getting one opaque foreign-key failure.
	if _, err := s.store.GetCampaign(ctx, campaignID); err != nil {
		if errors.Is(err, errNotFound) {
			writeError(w, http.StatusNotFound, "campaign not found")
			return
		}
		serverError(w, err)
		return
	}

	exists, err := s.store.VehicleExists(ctx, vin)
	if err != nil {
		serverError(w, err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, fmt.Sprintf("vehicle %q not found", vin))
		return
	}

	if err := s.store.AddVehicleToCampaign(ctx, campaignID, vin); err != nil {
		serverError(w, err)
		return
	}

	// Return the campaign as it now stands, so the caller can see the full
	// vehicle list without a second request.
	campaign, err := s.store.GetCampaign(ctx, campaignID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, campaign)
}

// writeJSON writes v with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	// The status line and headers are already gone by now, so a failure here
	// cannot be reported to the client -- only logged.
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

// writeError writes an errorResponse with the given status code.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

// serverError logs the real cause and tells the client nothing about it.
// Internal detail -- table names, SQL, connection strings -- must not leak.
func serverError(w http.ResponseWriter, err error) {
	log.Printf("internal error: %v", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

// decodeJSON reads a JSON request body into dst.
//
// DisallowUnknownFields means a typo like "target_feature_code" is reported
// instead of being silently ignored, which would otherwise leave the client
// thinking it had set something it had not.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}

	// A second value means the body was something like `{...}{...}`. Decoding
	// again must hit EOF; anything else is trailing junk.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("body must contain a single JSON object")
	}

	return nil
}

// decodeError turns encoding/json's errors into messages a client can act on.
func decodeError(err error) error {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	var maxBytesErr *http.MaxBytesError

	switch {
	case errors.As(err, &syntaxErr):
		return fmt.Errorf("malformed JSON at character %d", syntaxErr.Offset)

	case errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("malformed JSON: the body ends mid-value")

	case errors.As(err, &typeErr):
		return fmt.Errorf("field %q must be of type %s", typeErr.Field, typeErr.Type)

	case errors.Is(err, io.EOF):
		return errors.New("a JSON request body is required")

	case errors.As(err, &maxBytesErr):
		return fmt.Errorf("request body must not exceed %d bytes", maxBytesErr.Limit)

	// encoding/json does not export a type for this one, so the prefix is the
	// only thing available to match on.
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return fmt.Errorf("unknown field %s",
			strings.TrimPrefix(err.Error(), "json: unknown field "))

	default:
		return err
	}
}
