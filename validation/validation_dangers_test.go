package validation_test

import (
	"strings"
	"testing"

	"github.com/tespeleta/gosmithy/validation"
)

// validationDangerCases are invalid models that must be rejected by
// validation.Validate. Substrings follow the stable-fragment convention: the
// severity must be DANGER and the message must name the problem.
var validationDangerCases = []struct {
	name   string
	source string
	substr string
}{
	{
		name: "map_key_not_string",
		source: `$version: "2.0"
namespace tdd

map M {
    key: Integer
    value: String
}

structure In {
    m: M
}`,
		substr: "map key",
	},
	{
		name: "resource_identifier_not_string",
		source: `$version: "2.0"
namespace tdd

resource R {
    identifiers: {
        id: Integer
    }
}

service S {
    version: "1.0.0"
    resources: [R]
}`,
		substr: "identifier",
	},
	{
		name: "fractional_range_on_integer",
		source: `$version: "2.0"
namespace tdd

@range(min: 1.5)
integer Bad

structure In {
    bad: Bad
}`,
		substr: "range",
	},
	{
		// float64 would round this bound to 1.0 and accept it.
		name: "fractional_range_on_big_integer",
		source: `$version: "2.0"
namespace tdd

@range(min: 1.0000000000000000000000000001)
bigInteger Bad

structure In {
    bad: Bad
}`,
		substr: "fractional",
	},
	{
		name: "range_min_greater_than_max",
		source: `$version: "2.0"
namespace tdd

@range(min: 10, max: 1)
integer Bad

structure In {
    bad: Bad
}`,
		substr: "greater than",
	},
	{
		name: "duplicate_json_name",
		source: `$version: "2.0"
namespace tdd

structure In {
    @jsonName("x")
    a: String

    @jsonName("x")
    b: String
}`,
		substr: "jsonName",
	},
	{
		name: "http_code_out_of_range",
		source: `$version: "2.0"
namespace tdd

@http(method: "GET", uri: "/x", code: 42)
operation Op {}

service S {
    version: "1.0.0"
    operations: [Op]
}`,
		substr: "42",
	},
}

func TestValidationDangers(t *testing.T) {
	for _, tc := range validationDangerCases {
		t.Run(tc.name, func(t *testing.T) {
			m := assemble(t, tc.source)
			requireDangerContaining(t, validation.Validate(m), tc.substr)
		})
	}
}

func requireDangerContaining(t *testing.T, events []validation.Event, substr string) {
	t.Helper()
	for _, e := range events {
		if e.Severity == validation.Danger &&
			strings.Contains(strings.ToLower(e.FullMessage()), strings.ToLower(substr)) {
			return
		}
	}
	t.Fatalf("want a DANGER containing %q, got %v", substr, events)
}

// constraintTraitCases pins the event ID and message for each rejected trait.
var constraintTraitCases = []struct {
	name   string
	source string
	id     string
	substr string
}{
	{
		name: "length_on_integer",
		source: `$version: "2.0"
namespace tdd

@length(min: 1)
integer Bad
`,
		id:     validation.ModelInvalidTraitTarget,
		substr: "string, blob, list, set, or map",
	},
	{
		name: "length_negative_min",
		source: `$version: "2.0"
namespace tdd

@length(min: -1)
string Bad
`,
		id:     validation.ModelInvalidTraitValue,
		substr: "negative",
	},
	{
		name: "length_min_greater_than_max",
		source: `$version: "2.0"
namespace tdd

@length(min: 5, max: 2)
string Bad
`,
		id:     validation.ModelInvalidTraitValue,
		substr: "greater than its `max`",
	},
	{
		name: "range_on_string",
		source: `$version: "2.0"
namespace tdd

@range(min: 1, max: 2)
string Bad
`,
		id:     validation.ModelInvalidTraitTarget,
		substr: "numeric",
	},
	{
		name: "range_min_greater_than_max",
		source: `$version: "2.0"
namespace tdd

@range(min: 2, max: 1)
integer Bad
`,
		id:     validation.ModelInvalidTraitValue,
		substr: "greater than",
	},
	{
		name: "pattern_on_integer",
		source: `$version: "2.0"
namespace tdd

@pattern("^[a-z]+$")
integer Bad
`,
		id:     validation.ModelInvalidTraitTarget,
		substr: "string shapes",
	},
	{
		name: "pattern_invalid_regex",
		source: `$version: "2.0"
namespace tdd

@pattern("[")
string Bad
`,
		id:     validation.ModelInvalidTraitValue,
		substr: "regular expression",
	},
	{
		name: "unique_items_on_structure",
		source: `$version: "2.0"
namespace tdd

@uniqueItems
structure Bad {}
`,
		id:     validation.ModelInvalidTraitTarget,
		substr: "list or set",
	},
	{
		name: "default_wrong_type",
		source: `$version: "2.0"
namespace tdd

structure Bad {
    count: Integer = "not a number"
}
`,
		id:     validation.ModelInvalidTraitValue,
		substr: "does not match its target type",
	},
	{
		name: "default_violates_constraints",
		source: `$version: "2.0"
namespace tdd

structure Bad {
    @length(min: 1, max: 3)
    name: String = "too long"
}
`,
		id:     validation.ModelInvalidTraitValue,
		substr: "violates a constraint",
	},
}

func TestConstraintTraitEvents(t *testing.T) {
	for _, tc := range constraintTraitCases {
		t.Run(tc.name, func(t *testing.T) {
			m := assemble(t, tc.source)
			e := findEvent(t, validation.Validate(m), tc.id)
			if !strings.Contains(e.Message, tc.substr) {
				t.Errorf("message %q does not contain %q", e.Message, tc.substr)
			}
		})
	}
}
