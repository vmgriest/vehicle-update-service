package main

// End-to-end tests: a request goes through the real routing table, the real
// handlers, and a real PostgreSQL loaded with the real 25-vehicle fixture.
//
// These are the tests that prove the API behaves as the assignment describes.
// Nothing is mocked. httptest.NewRequest builds a request in memory and
// httptest.NewRecorder captures the response, so no network or port is
// involved -- it is the same handler code the real server runs, just called
// directly. That makes them fast (the whole suite is about 4 seconds) while
// still exercising routing, JSON encoding, SQL, and transactions for real.
//
// Shared helpers (newTestServer, do, decodeBody, requireStatus) live in
// main_test.go.

import (
	"net/http"
	"strings"
	"testing"
)

// Fixture facts, taken from the assignment: B7STG is carried by all four F150s
// and by nothing else.
const (
	sharedF150Code = "B7STG"
	f150VIN        = "1FTFW1E89PFA12345"
	escapeVIN      = "1FMCU9G68MUA23456" // an Escape: does not carry B7STG
	unknownCode    = "ZZZZ9"             // well-formed, but on no vehicle
)

var f150VINs = []string{
	"1FTFW1E89PFA12345",
	"1FTFW1E89PFA12346",
	"1FTFW1E89PFA12347",
	"1FTFW1E89PFA12348",
}

func TestListVehicles(t *testing.T) {
	srv := newTestServer(t)

	rec := do(t, srv, http.MethodGet, "/vehicles", "")
	requireStatus(t, rec, http.StatusOK)

	vehicles := decodeBody[[]Vehicle](t, rec)
	if len(vehicles) != 25 {
		t.Fatalf("got %d vehicles, want 25", len(vehicles))
	}

	for _, v := range vehicles {
		if v.VIN == "" || v.Model == "" || v.SoftwareVersion == "" {
			t.Errorf("incomplete vehicle: %+v", v)
		}
		// The spec requires feature_codes on every vehicle response.
		if len(v.FeatureCodes) != 20 {
			t.Errorf("%s has %d feature codes, want 20", v.VIN, len(v.FeatureCodes))
		}
	}
}

// The assignment's own worked example, and the single most valuable assertion
// in the suite: targeting B7STG must assign exactly the four F150s.
func TestCreateCampaignAssignsVehiclesByFeatureCode(t *testing.T) {
	srv := newTestServer(t)

	rec := do(t, srv, http.MethodPost, "/campaigns", `{
		"id": "campaign-1",
		"name": "Summer software update",
		"target_version": "4.3.0",
		"target_feature_codes": ["`+sharedF150Code+`"]
	}`)
	requireStatus(t, rec, http.StatusCreated)

	c := decodeBody[Campaign](t, rec)
	if c.ID != "campaign-1" || c.Name != "Summer software update" || c.TargetVersion != "4.3.0" {
		t.Errorf("campaign fields wrong: %+v", c)
	}
	if c.Status != "DRAFT" {
		t.Errorf("status = %q, want DRAFT", c.Status)
	}
	assertSameVINs(t, c.VehicleVINs, f150VINs)
}

func TestCreateCampaignWithoutTargetCodesAssignsNoVehicles(t *testing.T) {
	srv := newTestServer(t)

	for _, body := range []string{
		`{"id":"no-codes","name":"n","target_version":"1.0"}`,
		`{"id":"empty-codes","name":"n","target_version":"1.0","target_feature_codes":[]}`,
	} {
		rec := do(t, srv, http.MethodPost, "/campaigns", body)
		requireStatus(t, rec, http.StatusCreated)

		c := decodeBody[Campaign](t, rec)
		if len(c.VehicleVINs) != 0 || len(c.TargetFeatureCodes) != 0 {
			t.Errorf("%s: got vins=%v codes=%v, want both empty", body, c.VehicleVINs, c.TargetFeatureCodes)
		}

		// An uninitialised Go slice marshals to null. The contract says these
		// fields are always arrays, so check the raw JSON, not just the length.
		raw := rec.Body.String()
		if !strings.Contains(raw, `"vehicle_vins":[]`) ||
			!strings.Contains(raw, `"target_feature_codes":[]`) {
			t.Errorf("empty arrays encoded as null somewhere: %s", raw)
		}
	}
}

func TestCreateCampaignWithMultipleCodesMatchesAny(t *testing.T) {
	srv := newTestServer(t)

	// One code on the F150s, one on an Escape: the campaign must contain the
	// union, not the intersection.
	escape := vehicleByVIN(t, srv, escapeVIN)
	escapeOnly := uniqueCodeOf(t, srv, escape)

	rec := do(t, srv, http.MethodPost, "/campaigns", `{
		"id": "multi", "name": "n", "target_version": "1.0",
		"target_feature_codes": ["`+sharedF150Code+`", "`+escapeOnly+`"]
	}`)
	requireStatus(t, rec, http.StatusCreated)

	c := decodeBody[Campaign](t, rec)
	assertSameVINs(t, c.VehicleVINs, append(append([]string{}, f150VINs...), escapeVIN))
}

func TestDuplicateTargetCodesDoNotDuplicateAnything(t *testing.T) {
	srv := newTestServer(t)

	rec := do(t, srv, http.MethodPost, "/campaigns", `{
		"id":"dupes","name":"n","target_version":"1.0",
		"target_feature_codes":["`+sharedF150Code+`","`+sharedF150Code+`","`+sharedF150Code+`"]
	}`)
	requireStatus(t, rec, http.StatusCreated)

	c := decodeBody[Campaign](t, rec)
	if len(c.TargetFeatureCodes) != 1 {
		t.Errorf("target_feature_codes = %v, want one entry", c.TargetFeatureCodes)
	}
	assertSameVINs(t, c.VehicleVINs, f150VINs)
}

func TestGetCampaign(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", sharedF150Code)

	rec := do(t, srv, http.MethodGet, "/campaigns/campaign-1", "")
	requireStatus(t, rec, http.StatusOK)

	c := decodeBody[Campaign](t, rec)
	if c.ID != "campaign-1" {
		t.Errorf("id = %q", c.ID)
	}
	assertSameVINs(t, c.VehicleVINs, f150VINs)
}

func TestListCampaigns(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "one", sharedF150Code)
	createCampaign(t, srv, "two", "")

	rec := do(t, srv, http.MethodGet, "/campaigns", "")
	requireStatus(t, rec, http.StatusOK)

	list := decodeBody[[]Campaign](t, rec)
	if len(list) != 2 {
		t.Fatalf("got %d campaigns, want 2", len(list))
	}
	for _, c := range list {
		if c.ID == "one" {
			// Guards against the two-LEFT-JOIN bug, where each array comes
			// back with every value repeated.
			assertSameVINs(t, c.VehicleVINs, f150VINs)
		}
	}
}

func TestAddVehicleToCampaign(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", sharedF150Code)

	// The Escape carries none of the campaign's target codes. A manual add is
	// allowed to ignore that.
	rec := do(t, srv, http.MethodPost, "/campaigns/campaign-1/vehicles",
		`{"vin":"`+escapeVIN+`"}`)
	requireStatus(t, rec, http.StatusOK)

	c := decodeBody[Campaign](t, rec)
	assertSameVINs(t, c.VehicleVINs, append(append([]string{}, f150VINs...), escapeVIN))
}

func TestAddVehicleIsIdempotent(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", sharedF150Code)

	cases := []struct {
		name string
		vin  string
	}{
		// Already present because feature-code targeting put it there.
		{"vehicle already assigned by targeting", f150VIN},
		// Already present because a previous manual add put it there.
		{"vehicle already added by hand", escapeVIN},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			first := do(t, srv, http.MethodPost, "/campaigns/campaign-1/vehicles",
				`{"vin":"`+tc.vin+`"}`)
			requireStatus(t, first, http.StatusOK)
			before := decodeBody[Campaign](t, first)

			second := do(t, srv, http.MethodPost, "/campaigns/campaign-1/vehicles",
				`{"vin":"`+tc.vin+`"}`)
			requireStatus(t, second, http.StatusOK)
			after := decodeBody[Campaign](t, second)

			if len(after.VehicleVINs) != len(before.VehicleVINs) {
				t.Errorf("vehicle count changed from %d to %d on repeat add",
					len(before.VehicleVINs), len(after.VehicleVINs))
			}
			if countOccurrences(after.VehicleVINs, tc.vin) != 1 {
				t.Errorf("%s appears %d times, want once",
					tc.vin, countOccurrences(after.VehicleVINs, tc.vin))
			}
		})
	}
}

// --- error cases -----------------------------------------------------------

func TestNotFound(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", "")

	t.Run("unknown campaign", func(t *testing.T) {
		rec := do(t, srv, http.MethodGet, "/campaigns/does-not-exist", "")
		requireError(t, rec, http.StatusNotFound)
	})

	t.Run("adding to an unknown campaign", func(t *testing.T) {
		rec := do(t, srv, http.MethodPost, "/campaigns/does-not-exist/vehicles",
			`{"vin":"`+f150VIN+`"}`)
		requireError(t, rec, http.StatusNotFound)
	})

	t.Run("adding an unknown vehicle", func(t *testing.T) {
		rec := do(t, srv, http.MethodPost, "/campaigns/campaign-1/vehicles",
			`{"vin":"NO-SUCH-VIN"}`)
		requireError(t, rec, http.StatusNotFound)
	})
}

func TestDuplicateCampaignID(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", sharedF150Code)

	rec := do(t, srv, http.MethodPost, "/campaigns",
		`{"id":"campaign-1","name":"different","target_version":"9.9.9"}`)
	requireError(t, rec, http.StatusConflict)

	// The original must be untouched.
	existing := do(t, srv, http.MethodGet, "/campaigns/campaign-1", "")
	requireStatus(t, existing, http.StatusOK)
	if c := decodeBody[Campaign](t, existing); c.TargetVersion != "4.3.0" {
		t.Errorf("original campaign was modified: %+v", c)
	}
}

func TestCreateCampaignRejectsBadRequests(t *testing.T) {
	srv := newTestServer(t)

	tests := []struct {
		name string
		body string
	}{
		{"missing id", `{"name":"n","target_version":"1.0"}`},
		{"missing name", `{"id":"x","target_version":"1.0"}`},
		{"missing target_version", `{"id":"x","name":"n"}`},
		{"empty id", `{"id":"","name":"n","target_version":"1.0"}`},
		{"whitespace name", `{"id":"x","name":"   ","target_version":"1.0"}`},
		{"empty target_version", `{"id":"x","name":"n","target_version":""}`},

		{"code with no digit", `{"id":"x","name":"n","target_version":"1.0","target_feature_codes":["ABCDE"]}`},
		{"code with no letter", `{"id":"x","name":"n","target_version":"1.0","target_feature_codes":["12345"]}`},
		{"lowercase code", `{"id":"x","name":"n","target_version":"1.0","target_feature_codes":["b7stg"]}`},
		{"code too long", `{"id":"x","name":"n","target_version":"1.0","target_feature_codes":["B7STGX"]}`},
		{"unknown code", `{"id":"x","name":"n","target_version":"1.0","target_feature_codes":["` + unknownCode + `"]}`},
		{"one known code and one unknown",
			`{"id":"x","name":"n","target_version":"1.0","target_feature_codes":["` + sharedF150Code + `","` + unknownCode + `"]}`},

		{"not json", `hello`},
		{"truncated json", `{"id":"x"`},
		{"empty body", ``},
		{"unknown field", `{"id":"x","name":"n","target_version":"1.0","target_feature_code":["B7STG"]}`},
		{"wrong field type", `{"id":123,"name":"n","target_version":"1.0"}`},
		{"two json objects", `{"id":"a","name":"n","target_version":"1"}{"id":"b"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, srv, http.MethodPost, "/campaigns", tt.body)
			requireError(t, rec, http.StatusBadRequest)

			// All-or-nothing: a rejected request must leave nothing behind.
			if n := countCampaigns(t, srv); n != 0 {
				t.Errorf("rejected request created %d campaign(s)", n)
			}
		})
	}
}

func TestAddVehicleRejectsBadRequests(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", "")

	for _, tt := range []struct{ name, body string }{
		{"missing vin", `{}`},
		{"empty vin", `{"vin":""}`},
		{"whitespace vin", `{"vin":"   "}`},
		{"wrong type", `{"vin":42}`},
		{"unknown field", `{"vehicle_vin":"x"}`},
		{"not json", `nope`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, srv, http.MethodPost, "/campaigns/campaign-1/vehicles", tt.body)
			requireError(t, rec, http.StatusBadRequest)
		})
	}
}

// --- helpers ---------------------------------------------------------------

// createCampaign makes a campaign and fails the test if it cannot. Pass an
// empty code to create one with no targeting.
func createCampaign(t *testing.T, srv *Server, id, code string) Campaign {
	t.Helper()

	body := `{"id":"` + id + `","name":"Summer software update","target_version":"4.3.0"`
	if code != "" {
		body += `,"target_feature_codes":["` + code + `"]`
	}
	body += `}`

	rec := do(t, srv, http.MethodPost, "/campaigns", body)
	requireStatus(t, rec, http.StatusCreated)
	return decodeBody[Campaign](t, rec)
}

func vehicleByVIN(t *testing.T, srv *Server, vin string) Vehicle {
	t.Helper()

	rec := do(t, srv, http.MethodGet, "/vehicles", "")
	requireStatus(t, rec, http.StatusOK)

	for _, v := range decodeBody[[]Vehicle](t, rec) {
		if v.VIN == vin {
			return v
		}
	}
	t.Fatalf("vehicle %s not in the fixture", vin)
	return Vehicle{}
}

// uniqueCodeOf returns a feature code carried by v and by no other vehicle.
func uniqueCodeOf(t *testing.T, srv *Server, v Vehicle) string {
	t.Helper()

	rec := do(t, srv, http.MethodGet, "/vehicles", "")
	requireStatus(t, rec, http.StatusOK)
	all := decodeBody[[]Vehicle](t, rec)

	counts := map[string]int{}
	for _, other := range all {
		for _, code := range other.FeatureCodes {
			counts[code]++
		}
	}
	for _, code := range v.FeatureCodes {
		if counts[code] == 1 {
			return code
		}
	}
	t.Fatalf("%s has no unique feature code", v.VIN)
	return ""
}

func assertSameVINs(t *testing.T, got, want []string) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("got %d VINs %v, want %d %v", len(got), got, len(want), want)
	}
	for _, w := range want {
		if countOccurrences(got, w) != 1 {
			t.Errorf("VIN %s appears %d times in %v, want once", w, countOccurrences(got, w), got)
		}
	}
}

func countOccurrences(list []string, want string) int {
	n := 0
	for _, v := range list {
		if v == want {
			n++
		}
	}
	return n
}

// --- optional endpoints: update, delete, unassign -------------------------

func TestUpdateCampaign(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", sharedF150Code)

	t.Run("updates only the fields supplied", func(t *testing.T) {
		rec := do(t, srv, http.MethodPatch, "/campaigns/campaign-1",
			`{"name":"Renamed"}`)
		requireStatus(t, rec, http.StatusOK)

		c := decodeBody[Campaign](t, rec)
		if c.Name != "Renamed" {
			t.Errorf("name = %q, want Renamed", c.Name)
		}
		// Everything else must survive untouched.
		if c.TargetVersion != "4.3.0" || c.Status != statusDraft {
			t.Errorf("unrelated fields changed: %+v", c)
		}
		assertSameVINs(t, c.VehicleVINs, f150VINs)
	})

	t.Run("updates several fields at once", func(t *testing.T) {
		rec := do(t, srv, http.MethodPatch, "/campaigns/campaign-1",
			`{"name":"Both","target_version":"5.0.0"}`)
		requireStatus(t, rec, http.StatusOK)

		c := decodeBody[Campaign](t, rec)
		if c.Name != "Both" || c.TargetVersion != "5.0.0" {
			t.Errorf("got %+v", c)
		}
	})
}

func TestCampaignStatusTransitions(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", "")

	t.Run("new campaigns start as DRAFT", func(t *testing.T) {
		rec := do(t, srv, http.MethodGet, "/campaigns/campaign-1", "")
		requireStatus(t, rec, http.StatusOK)
		if c := decodeBody[Campaign](t, rec); c.Status != statusDraft {
			t.Errorf("status = %q, want DRAFT", c.Status)
		}
	})

	t.Run("DRAFT to ACTIVE is allowed", func(t *testing.T) {
		rec := do(t, srv, http.MethodPatch, "/campaigns/campaign-1", `{"status":"ACTIVE"}`)
		requireStatus(t, rec, http.StatusOK)
		if c := decodeBody[Campaign](t, rec); c.Status != statusActive {
			t.Errorf("status = %q, want ACTIVE", c.Status)
		}
	})

	t.Run("activating an already-active campaign is a no-op", func(t *testing.T) {
		rec := do(t, srv, http.MethodPatch, "/campaigns/campaign-1", `{"status":"ACTIVE"}`)
		requireStatus(t, rec, http.StatusOK)
	})

	t.Run("ACTIVE back to DRAFT is refused", func(t *testing.T) {
		rec := do(t, srv, http.MethodPatch, "/campaigns/campaign-1", `{"status":"DRAFT"}`)
		requireError(t, rec, http.StatusConflict)

		// And the campaign must still be ACTIVE.
		get := do(t, srv, http.MethodGet, "/campaigns/campaign-1", "")
		if c := decodeBody[Campaign](t, get); c.Status != statusActive {
			t.Errorf("status changed anyway: %q", c.Status)
		}
	})
}

func TestUpdateCampaignRejectsBadRequests(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", "")

	for _, tt := range []struct{ name, body string }{
		{"no fields at all", `{}`},
		{"empty name", `{"name":""}`},
		{"whitespace target_version", `{"target_version":"  "}`},
		{"unknown status", `{"status":"PAUSED"}`},
		{"lowercase status", `{"status":"active"}`},
		{"id is not updatable", `{"id":"something-else"}`},
		{"re-targeting is not supported", `{"target_feature_codes":["B7STG"]}`},
		{"malformed json", `{`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, srv, http.MethodPatch, "/campaigns/campaign-1", tt.body)
			requireError(t, rec, http.StatusBadRequest)
		})
	}

	t.Run("unknown campaign", func(t *testing.T) {
		rec := do(t, srv, http.MethodPatch, "/campaigns/nope", `{"name":"x"}`)
		requireError(t, rec, http.StatusNotFound)
	})
}

func TestDeleteCampaign(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", sharedF150Code)

	rec := do(t, srv, http.MethodDelete, "/campaigns/campaign-1", "")
	requireStatus(t, rec, http.StatusNoContent)
	if rec.Body.Len() != 0 {
		t.Errorf("204 should have an empty body, got %q", rec.Body.String())
	}

	// Gone from both the collection and the single-item route.
	if n := countCampaigns(t, srv); n != 0 {
		t.Errorf("%d campaigns left after delete", n)
	}
	requireError(t, do(t, srv, http.MethodGet, "/campaigns/campaign-1", ""), http.StatusNotFound)

	t.Run("deleting again is 404", func(t *testing.T) {
		requireError(t, do(t, srv, http.MethodDelete, "/campaigns/campaign-1", ""), http.StatusNotFound)
	})

	t.Run("the vehicles themselves survive", func(t *testing.T) {
		list := do(t, srv, http.MethodGet, "/vehicles", "")
		requireStatus(t, list, http.StatusOK)
		if v := decodeBody[[]Vehicle](t, list); len(v) != 25 {
			t.Errorf("got %d vehicles after deleting a campaign, want 25", len(v))
		}
	})
}

func TestRemoveVehicleFromCampaign(t *testing.T) {
	srv := newTestServer(t)
	createCampaign(t, srv, "campaign-1", sharedF150Code)

	t.Run("removes one vehicle and leaves the rest", func(t *testing.T) {
		rec := do(t, srv, http.MethodDelete, "/campaigns/campaign-1/vehicles/"+f150VIN, "")
		requireStatus(t, rec, http.StatusNoContent)

		get := do(t, srv, http.MethodGet, "/campaigns/campaign-1", "")
		c := decodeBody[Campaign](t, get)
		if countOccurrences(c.VehicleVINs, f150VIN) != 0 {
			t.Errorf("%s still assigned: %v", f150VIN, c.VehicleVINs)
		}
		if len(c.VehicleVINs) != 3 {
			t.Errorf("got %d VINs, want the other 3", len(c.VehicleVINs))
		}
	})

	t.Run("the vehicle itself is not deleted", func(t *testing.T) {
		list := do(t, srv, http.MethodGet, "/vehicles", "")
		if v := decodeBody[[]Vehicle](t, list); len(v) != 25 {
			t.Errorf("got %d vehicles, want 25", len(v))
		}
	})

	t.Run("removing it again is 404", func(t *testing.T) {
		rec := do(t, srv, http.MethodDelete, "/campaigns/campaign-1/vehicles/"+f150VIN, "")
		requireError(t, rec, http.StatusNotFound)
	})

	t.Run("a vehicle that was never assigned is 404", func(t *testing.T) {
		rec := do(t, srv, http.MethodDelete, "/campaigns/campaign-1/vehicles/"+escapeVIN, "")
		requireError(t, rec, http.StatusNotFound)
	})

	t.Run("unknown campaign is 404", func(t *testing.T) {
		rec := do(t, srv, http.MethodDelete, "/campaigns/nope/vehicles/"+f150VIN, "")
		requireError(t, rec, http.StatusNotFound)
	})

	t.Run("a removed vehicle can be added back", func(t *testing.T) {
		add := do(t, srv, http.MethodPost, "/campaigns/campaign-1/vehicles",
			`{"vin":"`+f150VIN+`"}`)
		requireStatus(t, add, http.StatusOK)
		if c := decodeBody[Campaign](t, add); countOccurrences(c.VehicleVINs, f150VIN) != 1 {
			t.Errorf("re-add did not restore exactly one entry: %v", c.VehicleVINs)
		}
	})
}
