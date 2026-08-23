package main

// Unit tests for the input rules. No database, no HTTP -- these run under
// `go test -short`.
//
// Every test here is "table-driven", the standard Go pattern: instead of
// writing one function per case, you declare a slice of cases and loop over
// them. It keeps the cases readable as a list, and t.Run gives each one its own
// name in the output so a failure says exactly which case broke.
//
// Go finds these automatically: any function named TestXxx(t *testing.T) in a
// file ending _test.go is a test. The *testing.T is how you report failures --
// t.Errorf marks the test failed but keeps going, t.Fatalf stops immediately.

import (
	"reflect"
	"strings"
	"testing"
)

func TestValidFeatureCode(t *testing.T) {
	tests := []struct {
		name string
		code string
		want bool
	}{
		{"the assignment's example", "B7STG", true},
		{"letters and digits alternating", "A1B2C", true},
		{"one letter, four digits", "A0000", true},
		{"one digit, four letters", "ABCD0", true},

		{"no digit", "ABCDE", false},
		{"no letter", "12345", false},
		{"lowercase", "b7stg", false},
		{"mixed case", "B7sTG", false},
		{"too long", "B7STGX", false},
		{"too short", "B7ST", false},
		{"empty", "", false},
		{"punctuation", "B7ST-", false},
		{"space", "B7ST ", false},
		{"underscore", "B_7ST", false},
		// A multi-byte character makes len() exceed five, so it is rejected
		// on length before the character test is reached.
		{"non-ascii", "B7STé", false},
	}

	// range walks the slice; the underscore discards the index, which we do not
	// need. t.Run makes each case a named subtest.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validFeatureCode(tt.code); got != tt.want {
				t.Errorf("validFeatureCode(%q) = %v, want %v", tt.code, got, tt.want)
			}
		})
	}
}

func TestNormalizeFeatureCodes(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  []string
	}{
		{"nil", nil, nil},
		{"empty", []string{}, nil},
		{"no duplicates keeps order", []string{"B7STG", "A1B2C"}, []string{"B7STG", "A1B2C"}},
		{"duplicates collapse", []string{"B7STG", "B7STG"}, []string{"B7STG"}},
		{"first occurrence wins the position",
			[]string{"A1B2C", "B7STG", "A1B2C"}, []string{"A1B2C", "B7STG"}},
		{"all identical", []string{"B7STG", "B7STG", "B7STG"}, []string{"B7STG"}},
		// Case is not folded: the spec says codes are uppercase, so these are
		// two different (and one invalid) codes, not one.
		{"case is not folded", []string{"B7STG", "b7stg"}, []string{"B7STG", "b7stg"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeFeatureCodes(tt.input); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("normalizeFeatureCodes(%v) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestValidateNewCampaign(t *testing.T) {
	// createCampaignRequest uses pointer fields so a missing key and an empty
	// value can be told apart. Go has no way to write &"literal", so these two
	// tiny helpers take a value and hand back its address.
	// `c ...string` is a variadic parameter: codes("A","B") arrives as a slice.
	str := func(s string) *string { return &s }
	codes := func(c ...string) *[]string { return &c }

	valid := createCampaignRequest{
		ID: str("campaign-1"), Name: str("Summer"), TargetVersion: str("4.3.0"),
	}

	tests := []struct {
		name        string
		req         createCampaignRequest
		wantMessage string // "" means the request must be accepted
	}{
		{"valid without codes", valid, ""},
		{"valid with codes", createCampaignRequest{
			ID: str("c"), Name: str("n"), TargetVersion: str("1.0"),
			TargetFeatureCodes: codes("B7STG", "A1B2C"),
		}, ""},
		{"valid with an empty code list", createCampaignRequest{
			ID: str("c"), Name: str("n"), TargetVersion: str("1.0"),
			TargetFeatureCodes: codes(),
		}, ""},

		{"missing id", createCampaignRequest{
			Name: str("n"), TargetVersion: str("1.0"),
		}, "id is required"},
		{"missing name", createCampaignRequest{
			ID: str("c"), TargetVersion: str("1.0"),
		}, "name is required"},
		{"missing target_version", createCampaignRequest{
			ID: str("c"), Name: str("n"),
		}, "target_version is required"},

		{"empty id", createCampaignRequest{
			ID: str(""), Name: str("n"), TargetVersion: str("1.0"),
		}, "id must not be empty"},
		{"whitespace name", createCampaignRequest{
			ID: str("c"), Name: str("   "), TargetVersion: str("1.0"),
		}, "name must not be empty"},
		{"tab-only target_version", createCampaignRequest{
			ID: str("c"), Name: str("n"), TargetVersion: str("\t"),
		}, "target_version must not be empty"},

		{"malformed code", createCampaignRequest{
			ID: str("c"), Name: str("n"), TargetVersion: str("1.0"),
			TargetFeatureCodes: codes("ABCDE"),
		}, "invalid code"},
		{"one good code and one bad", createCampaignRequest{
			ID: str("c"), Name: str("n"), TargetVersion: str("1.0"),
			TargetFeatureCodes: codes("B7STG", "nope!"),
		}, "invalid code"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validateNewCampaign(tt.req)

			if tt.wantMessage == "" {
				if got != "" {
					t.Errorf("got %q, want the request to be accepted", got)
				}
				return
			}
			if !strings.Contains(got, tt.wantMessage) {
				t.Errorf("got %q, want it to mention %q", got, tt.wantMessage)
			}
		})
	}
}

func TestRequiredString(t *testing.T) {
	str := func(s string) *string { return &s }

	if got := requiredString("vin", nil); got != "vin is required" {
		t.Errorf("nil pointer gave %q", got)
	}
	if got := requiredString("vin", str("  ")); got != "vin must not be empty" {
		t.Errorf("blank value gave %q", got)
	}
	if got := requiredString("vin", str("1FTFW1E89PFA12345")); got != "" {
		t.Errorf("valid value gave %q", got)
	}
}
