package golang

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tespeleta/gosmithy/model"
)

func TestGeneratedUnionAndMapValidation(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	m := assembleSources(t, `$version: "2.0"
namespace tdd

service S { operations: [Op] }

operation Op { input: In }

structure In {
    @required
    choice: Choice

    attributes: Attributes
    kindCounts: KindCounts
    choices: ChoiceList

    nested: Nested

    @required
    @jsonName("wire_name")
    @length(min: 3)
    name: String
}

structure Nested {
    @jsonName("wire_id")
    @length(min: 3)
    id: String
}

union Choice {
    @length(min: 2)
    label: String

    kind: Kind

    extra: Extra
}

structure Extra {
    @length(min: 2)
    value: String
}

enum Kind {
    @enumValue("alpha")
    ALPHA

    @enumValue("beta")
    BETA
}

map Attributes {
    @pattern("^[a-z]+$")
    key: String
    value: String
}

map KindCounts {
    key: Kind
    value: Integer
}

list ChoiceList {
    member: Choice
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

func ptr(v string) *string { return &v }

func errorsOf(t *testing.T, err error) smithy.ValidationErrors {
	t.Helper()
	errs, ok := err.(smithy.ValidationErrors)
	if !ok {
		t.Fatalf("error type = %T, want smithy.ValidationErrors", err)
	}
	return errs
}

func validInput() *In {
	return &In{
		Choice:     &ChoiceLabel{Value: "ok"},
		Attributes: Attributes{"abc": "x"},
		KindCounts: KindCounts{"alpha": 1},
		Choices:    ChoiceList{&ChoiceLabel{Value: "ok"}},
		Nested:     &Nested{Id: ptr("abc")},
		Name:       ptr("abcd"),
	}
}

func TestUnionAndMapValidation(t *testing.T) {
	if err := validInput().Validate(); err != nil {
		t.Fatalf("valid input: %v", err)
	}
	cases := []struct {
		name    string
		in      *In
		path    string
		code    string
		pointer string
	}{
		{"union string", &In{Choice: &ChoiceLabel{Value: "x"}, Name: ptr("abcd")}, "choice", "string.minLength", "/choice"},
		{"union enum", &In{Choice: &ChoiceKind{Value: Kind("gamma")}, Name: ptr("abcd")}, "choice", "enum.invalid", "/choice"},
		{"map key pattern", &In{Choice: &ChoiceLabel{Value: "ok"}, Attributes: Attributes{"BAD": "x"}, Name: ptr("abcd")}, "attributes[BAD]", "string.pattern", "/attributes/BAD"},
		{"map key enum", &In{Choice: &ChoiceLabel{Value: "ok"}, KindCounts: KindCounts{"gamma": 1}, Name: ptr("abcd")}, "kindCounts[gamma]", "enum.invalid", "/kindCounts/gamma"},
		{"list union", &In{Choice: &ChoiceLabel{Value: "ok"}, Choices: ChoiceList{&ChoiceLabel{Value: "x"}}, Name: ptr("abcd")}, "choices[0]", "string.minLength", "/choices/0"},
		{"wire name", &In{Choice: &ChoiceLabel{Value: "ok"}, Name: ptr("ab")}, "name", "string.minLength", "/wire_name"},
		{"nested wire name", &In{Choice: &ChoiceLabel{Value: "ok"}, Nested: &Nested{Id: ptr("ab")}, Name: ptr("abcd")}, "nested.id", "string.minLength", "/nested/wire_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Validate()
			if err == nil {
				t.Fatal("want a validation error")
			}
			errs := errorsOf(t, err)
			if len(errs.Errors) != 1 {
				t.Fatalf("errors = %+v, want 1", errs.Errors)
			}
			e := errs.Errors[0]
			if e.Path != tc.path || e.Code != tc.code {
				t.Errorf("error = {%s %s}, want {%s %s}", e.Path, e.Code, tc.path, tc.code)
			}
			if got := e.JSONPointer(); got != tc.pointer {
				t.Errorf("pointer = %q, want %q", got, tc.pointer)
			}
		})
	}
}

func TestUnionWrapperValidate(t *testing.T) {
	var choice Choice = &ChoiceKind{Value: Kind("gamma")}
	errs := errorsOf(t, choice.Validate())
	if len(errs.Errors) != 1 || errs.Errors[0].Code != "enum.invalid" {
		t.Fatalf("errors = %+v, want one enum.invalid", errs.Errors)
	}
}

func TestUnionInvalidValue(t *testing.T) {
	errs := errorsOf(t, (&ChoiceExtra{}).Validate())
	if len(errs.Errors) != 1 || errs.Errors[0].Code != "union.invalid" {
		t.Fatalf("wrapper errors = %+v, want union.invalid", errs.Errors)
	}
	in := &In{Choice: &ChoiceExtra{}, Name: ptr("abcd")}
	errs = errorsOf(t, in.Validate())
	if len(errs.Errors) != 1 || errs.Errors[0].Path != "choice" || errs.Errors[0].Code != "union.invalid" {
		t.Fatalf("input errors = %+v, want choice union.invalid", errs.Errors)
	}
}

func TestUnionAbortEarly(t *testing.T) {
	in := &In{Choice: &ChoiceLabel{Value: "x"}, Attributes: Attributes{"BAD": "x"}, Name: ptr("ab")}
	errs := errorsOf(t, in.ValidateWith(&smithy.Options{AbortEarly: true}))
	if len(errs.Errors) != 1 || errs.Errors[0].Path != "choice" {
		t.Fatalf("errors = %+v, want only choice", errs.Errors)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "types", "validate_union_map_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	runGo(t, dir, "test", "-run", "TestUnionAndMapValidation|TestUnionWrapperValidate|TestUnionInvalidValue|TestUnionAbortEarly", "./types")
}
