package smithy

import "testing"

func TestAddRecordsCodeAndParams(t *testing.T) {
	var errs ValidationErrors
	errs.Add("cityId", "cityId", "string.minLength", "must be at least 3 characters", map[string]any{"min": 3, "actual": 2})
	if len(errs.Errors) != 1 {
		t.Fatalf("errors = %d, want 1", len(errs.Errors))
	}
	e := errs.Errors[0]
	if e.Path != "cityId" || e.Code != "string.minLength" {
		t.Errorf("error = %+v, want path cityId and code string.minLength", e)
	}
	if e.Params["min"] != 3 || e.Params["actual"] != 2 {
		t.Errorf("params = %v, want min 3 and actual 2", e.Params)
	}
	if got := e.Message; got != "must be at least 3 characters" {
		t.Errorf("message = %q, want the default message", got)
	}
	if got := e.Error(); got != "cityId: must be at least 3 characters" {
		t.Errorf("Error() = %q", got)
	}
}

func TestJSONPointer(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"", ""},
		{"name", "/name"},
		{"items[0].name", "/items/0/name"},
		{"account.ratings[a]", "/account/ratings/a"},
		{"items[0]", "/items/0"},
		{"a.b[2].c", "/a/b/2/c"},
	} {
		e := ValidationError{Path: tc.path}
		if got := e.JSONPointer(); got != tc.want {
			t.Errorf("JSONPointer(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestAbortEarly(t *testing.T) {
	errs := NewValidationErrors(&Options{AbortEarly: true})
	errs.Add("name", "name", "required", "is required", nil)
	errs.Add("count", "count", "required", "is required", nil)
	if len(errs.Errors) != 1 || errs.Errors[0].Path != "name" {
		t.Fatalf("errors = %+v, want only the first", errs.Errors)
	}
}

func TestAbortEarlyAppliesToNestedErrors(t *testing.T) {
	nested := NewValidationErrors(&Options{AbortEarly: true})
	nested.Add("id", "id", "string.minLength", "must be at least 2 characters", nil)
	nested.Add("name", "name", "required", "is required", nil)

	errs := NewValidationErrors(&Options{AbortEarly: true})
	errs.AddNested("items[0]", "items[0]", nested.Err())
	errs.Add("count", "count", "number.minimum", "must be greater than or equal to 1", nil)
	if len(errs.Errors) != 1 || errs.Errors[0].Path != "items[0].id" {
		t.Fatalf("errors = %+v, want one prefixed nested error", errs.Errors)
	}
}

func TestMessageOverride(t *testing.T) {
	errs := NewValidationErrors(&Options{Messages: map[string]string{
		"string.minLength": "{actual} of at least {min}",
	}})
	errs.Add("name", "name", "string.minLength", "must be at least 3 characters", map[string]any{"min": 3, "actual": 2})
	errs.Add("count", "count", "required", "is required", nil)
	if got := errs.Errors[0].Message; got != "2 of at least 3" {
		t.Errorf("overridden message = %q", got)
	}
	if got := errs.Errors[1].Message; got != "is required" {
		t.Errorf("fallback message = %q, want the default", got)
	}
}

func TestJSONPointerUsesWirePath(t *testing.T) {
	var errs ValidationErrors
	errs.Add("name", "display_name", "required", "is required", nil)
	if got := errs.Errors[0].JSONPointer(); got != "/display_name" {
		t.Errorf("pointer = %q, want /display_name", got)
	}
}

func TestEmptyErrsIsNil(t *testing.T) {
	var errs ValidationErrors
	if errs.Err() != nil {
		t.Fatalf("Err() = %v, want nil", errs.Err())
	}
}
