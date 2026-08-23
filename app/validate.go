package main

import (
	"fmt"
	"strings"
)

// Input rules. These are pure functions with no database and no HTTP, which
// makes them the easiest part of the program to unit test.

// featureCodeLength is fixed by the spec: codes are exactly five characters.
const featureCodeLength = 5

// validFeatureCode reports whether a code is well-formed: exactly five
// characters, uppercase letters and digits only, with at least one of each.
//
// Written as a plain loop rather than a regular expression -- it states each
// rule from the spec directly, allocates nothing, and matches the CHECK
// constraint in schema.sql.
//
// Comparing bytes rather than runes is safe here and does the right thing for
// non-ASCII input: a multi-byte character makes len(code) exceed five, or
// fails the A-Z / 0-9 test, so it is rejected either way.
//
// This checks the shape only. Whether the code exists on a vehicle is a
// database question; see Store.UnknownFeatureCodes.
func validFeatureCode(code string) bool {
	if len(code) != featureCodeLength {
		return false
	}

	var hasLetter, hasDigit bool
	for i := 0; i < len(code); i++ {
		switch c := code[i]; {
		case c >= 'A' && c <= 'Z':
			hasLetter = true
		case c >= '0' && c <= '9':
			hasDigit = true
		default:
			return false
		}
	}

	return hasLetter && hasDigit
}

// normalizeFeatureCodes removes duplicates while keeping the original order,
// so a request that repeats a code produces one target row and one assignment.
//
// Codes are compared exactly as sent: no trimming and no case folding. The
// spec says a code is uppercase, so "b7stg" is invalid input rather than
// another way of writing "B7STG", and silently repairing it would hide a
// client bug.
func normalizeFeatureCodes(codes []string) []string {
	if len(codes) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(codes))
	unique := make([]string, 0, len(codes))
	for _, code := range codes {
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		unique = append(unique, code)
	}

	return unique
}

// validateNewCampaign checks a create request and returns a message describing
// the first problem, or "" if the request is fine.
//
// Returning the message rather than an error type keeps the handler simple:
// anything non-empty is a 400, and the string is what the client is told.
func validateNewCampaign(req createCampaignRequest) string {
	for _, field := range []struct {
		name  string
		value *string
	}{
		{"id", req.ID},
		{"name", req.Name},
		{"target_version", req.TargetVersion},
	} {
		if msg := requiredString(field.name, field.value); msg != "" {
			return msg
		}
	}

	// target_feature_codes is optional. When present, every code must be
	// well-formed -- one bad code rejects the whole request.
	if req.TargetFeatureCodes != nil {
		for _, code := range *req.TargetFeatureCodes {
			if !validFeatureCode(code) {
				return fmt.Sprintf(
					"target_feature_codes contains an invalid code %q: "+
						"a code is exactly %d characters, uppercase letters and digits only, "+
						"with at least one letter and one digit",
					code, featureCodeLength)
			}
		}
	}

	return ""
}

// validateUpdateCampaign checks a PATCH body and returns the first problem, or
// "" if it is fine.
//
// Every field is optional, but a field that IS present must be usable -- so
// {"name": ""} is rejected the same way it would be on create. A body with no
// fields at all is rejected too: it is almost always a client bug, and
// silently doing nothing would hide it.
func validateUpdateCampaign(req updateCampaignRequest) string {
	if req.Name == nil && req.TargetVersion == nil && req.Status == nil {
		return "no fields to update: provide at least one of name, target_version, status"
	}

	if req.Name != nil {
		if msg := requiredString("name", req.Name); msg != "" {
			return msg
		}
	}
	if req.TargetVersion != nil {
		if msg := requiredString("target_version", req.TargetVersion); msg != "" {
			return msg
		}
	}
	if req.Status != nil && !validStatus(*req.Status) {
		return fmt.Sprintf("status must be %q or %q, got %q",
			statusDraft, statusActive, *req.Status)
	}

	return ""
}

// validStatus reports whether s is a status the system recognises.
func validStatus(s string) bool {
	return s == statusDraft || s == statusActive
}

// validTransition reports whether a campaign may move from one status to
// another.
//
// DRAFT -> ACTIVE is the normal path, and staying put is always fine so a
// repeated activation is harmless. ACTIVE -> DRAFT is refused: once a campaign
// is live, vehicles may already have been told to update, and there is no
// meaningful sense in which that can be un-published. Cancelling a live
// campaign is a different operation and would deserve its own status.
func validTransition(from, to string) bool {
	if from == to {
		return true
	}
	return from == statusDraft && to == statusActive
}

// requiredString reports why a required field is unacceptable, or "" if it is
// fine. A nil pointer means the key was absent; an empty or whitespace-only
// value means it was present but unusable, and the two get different messages
// so the client knows which mistake it made.
func requiredString(field string, value *string) string {
	if value == nil {
		return field + " is required"
	}
	if strings.TrimSpace(*value) == "" {
		return field + " must not be empty"
	}
	return ""
}
