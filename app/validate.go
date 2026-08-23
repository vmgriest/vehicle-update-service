package main

// Input rules. These are pure functions with no database and no HTTP, which
// makes them the easiest part of the program to unit test.

// validFeatureCode reports whether a code is well-formed: exactly five
// characters, uppercase letters and digits only, with at least one of each.
//
// Written as a plain loop rather than a regular expression -- it states each
// rule from the spec directly, and matches the CHECK constraint in schema.sql.
//
// This checks the shape only. Whether the code exists on a vehicle is a
// database question; see Store.UnknownFeatureCodes.
//
// TODO(phase 4)
func validFeatureCode(code string) bool {
	panic("TODO: implement in phase 4")
}

// normalizeFeatureCodes removes duplicates while keeping the original order,
// so a request that repeats a code produces one target row and one assignment.
//
// TODO(phase 4)
func normalizeFeatureCodes(codes []string) []string {
	panic("TODO: implement in phase 4")
}

// validateNewCampaign checks a create request and returns a message describing
// the first problem, or "" if the request is fine.
//
// Rules: id, name, and target_version must be present and non-empty;
// target_feature_codes is optional, but every code supplied must be
// well-formed.
//
// TODO(phase 4)
func validateNewCampaign(req createCampaignRequest) string {
	panic("TODO: implement in phase 4")
}
