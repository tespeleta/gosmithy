package golang

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tespeleta/gosmithy/model"
)

func TestGeneratedValidationOptions(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	m := assembleSources(t, `$version: "2.0"
namespace tdd

service S { operations: [Op] }

operation Op { input: In }

structure In {
    @required
    @length(min: 3, max: 6)
    name: String

    @required
    @range(min: 1, max: 5)
    count: Integer

    @required
    @pattern("^[a-z]+$")
    code: String

    @required
    items: ItemList

    @required
    @length(min: 1, max: 2)
    attributes: Attributes
}

map Attributes {
    key: String
    value: String
}

list ItemList {
    member: Item
}

structure Item {
    @required
    @length(min: 2)
    id: String
}
`)
	files, diags, err := runGenerator(t, m, model.MustShapeID("tdd#S"), "example.com/contract", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	requireNoGeneratorDanger(t, diags)
	dir := t.TempDir()
	writeFiles(t, dir, files)
	testSrc := `package types

import (
	"testing"

	smithy "example.com/contract/internal/smithy"
)

func validationErrors(t *testing.T, err error) smithy.ValidationErrors {
	t.Helper()
	errs, ok := err.(smithy.ValidationErrors)
	if !ok {
		t.Fatalf("error type = %T, want smithy.ValidationErrors", err)
	}
	return errs
}

func ptrString(v string) *string { return &v }
func ptrInt32(v int32) *int32    { return &v }

func invalidInput() *In {
	return &In{Name: ptrString("ab"), Count: ptrInt32(9), Code: ptrString("ABC"), Items: ItemList{{Id: ptrString("x")}}, Attributes: Attributes{}}
}

func TestValidationCodesAndPointers(t *testing.T) {
	errs := validationErrors(t, invalidInput().Validate())
	if len(errs.Errors) != 5 {
		t.Fatalf("errors = %+v, want 5", errs.Errors)
	}
	want := map[string]string{
		"name":        "string.minLength",
		"count":       "number.maximum",
		"code":        "string.pattern",
		"items[0].id": "string.minLength",
		"attributes":  "map.minProperties",
	}
	for _, e := range errs.Errors {
		if want[e.Path] != e.Code {
			t.Errorf("error path %q has code %q, want %q", e.Path, e.Code, want[e.Path])
		}
	}
	if got := errs.Errors[0].Params["min"]; got != 3 {
		t.Errorf("name min param = %v, want 3", got)
	}
	if got := errs.Errors[0].Params["actual"]; got != 2 {
		t.Errorf("name actual param = %v, want 2", got)
	}
	if got := errs.Errors[1].Params["max"]; got != "5" {
		t.Errorf("count max param = %v, want 5", got)
	}
	if got := errs.Errors[4].Params["min"]; got != 1 {
		t.Errorf("attributes min param = %v, want 1", got)
	}
	if got := errs.Errors[3].JSONPointer(); got != "/items/0/id" {
		t.Errorf("pointer = %q, want /items/0/id", got)
	}
}

func TestAbortEarly(t *testing.T) {
	errs := validationErrors(t, invalidInput().ValidateWith(&smithy.Options{AbortEarly: true}))
	if len(errs.Errors) != 1 || errs.Errors[0].Path != "name" {
		t.Fatalf("errors = %+v, want only name", errs.Errors)
	}
}

func TestMessageOverride(t *testing.T) {
	in := &In{Name: ptrString("ab"), Count: ptrInt32(3), Code: ptrString("abc"), Items: ItemList{{Id: ptrString("ok")}}, Attributes: Attributes{"a": "b"}}
	errs := validationErrors(t, in.ValidateWith(&smithy.Options{Messages: map[string]string{
		"string.minLength": "{actual} of at least {min}",
	}}))
	if len(errs.Errors) != 1 {
		t.Fatalf("errors = %+v, want 1", errs.Errors)
	}
	if got := errs.Errors[0].Message; got != "2 of at least 3" {
		t.Errorf("message = %q, want the override", got)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "types", "validate_options_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	runGo(t, dir, "test", "-run", "TestValidationCodesAndPointers|TestAbortEarly|TestMessageOverride", "./types")
}
