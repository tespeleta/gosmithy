package golang

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tespeleta/gosmithy/codegen"
	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/model"
	"github.com/tespeleta/gosmithy/protocol/httpjson"
)

// assembleContractSources assembles user sources with the embedded contract traits.
func assembleContractSources(t *testing.T, sources ...string) *model.Model {
	t.Helper()
	files := make([]*idl.File, 0, len(sources)+1)
	for i, src := range sources {
		name := "contract-test" + string(rune('a'+i)) + ".smithy"
		file, err := idl.ParseWithOptions(name, src, idl.Options{Version: idl.V2_1, DefaultVersion: idl.V2_0})
		if err != nil {
			t.Fatalf("parsing source %d: %v", i, err)
		}
		files = append(files, file)
	}
	contracts, err := model.ParseContracts()
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := httpjson.Definition()
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, contracts, protocol)
	m, err := model.Assemble(files, model.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// smithySource replaces @@ with a JMESPath backtick.
// This lets Go raw strings carry expressions such as `5`.
func smithySource(src string) string {
	return strings.ReplaceAll(src, "@@", "`")
}

func TestGeneratedConditions(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	m := assembleContractSources(t, smithySource(`$version: "2.0"
namespace tdd

use smithy.contracts#conditions

service S { operations: [Op] }

operation Op { input: In }

@conditions({
    StartBeforeEnd: {
        documentation: "The start time must be strictly less than the end time"
        expression: "start < end"
    }
    HasLabel: {
        documentation: "A label is required"
        expression: "label != @@null@@"
    }
    ShortNotes: {
        documentation: "Notes must be short"
        expression: "length(notes) <= @@5@@"
    }
    TagsContain: {
        documentation: "Tags must contain the base tag"
        expression: "contains(tags, 'base')"
    }
    NameShape: {
        documentation: "The name must begin with acme- and end with -end"
        expression: "starts_with(name, 'acme-') && ends_with(name, '-end')"
    }
    MinBeforeMax: {
        documentation: "min must be less than max"
        expression: "min < max"
    }
    HasAttr: {
        documentation: "attributes must contain the base key"
        expression: "contains(attributes, 'base')"
    }
    ScoreAbove: {
        documentation: "the score must be above 1.5"
        expression: "score > @@1.5@@"
    }
    KindPrefix: {
        documentation: "the kind must start with al"
        expression: "starts_with(kind, 'al')"
    }
})
structure In {
    @required
    start: Timestamp

    @required
    end: Timestamp

    label: String
    notes: String
    tags: StringList
    name: String
    min: Integer
    max: Integer
    attributes: StringMap
    score: Double
    kind: Kind
}

list StringList {
    member: String
}

map StringMap {
    key: String
    value: String
}

enum Kind {
    @enumValue("alpha")
    ALPHA

    @enumValue("beta")
    BETA
}
`))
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
	"time"

	smithy "example.com/contract/internal/smithy"
)

func ptr(v string) *string { return &v }
func ptrInt32(v int32) *int32 { return &v }
func ptrFloat64(v float64) *float64 { return &v }
func ptrKind(v Kind) *Kind         { return &v }

func condErrors(t *testing.T, err error) smithy.ValidationErrors {
	t.Helper()
	errs, ok := err.(smithy.ValidationErrors)
	if !ok {
		t.Fatalf("error type = %T, want smithy.ValidationErrors", err)
	}
	return errs
}

func times() (time.Time, time.Time) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	return start, end
}

func validInput() *In {
	start, end := times()
	return &In{
		Start: &start,
		End:   &end,
		Label: ptr("label"),
		Notes: ptr("short"),
		Tags:       StringList{"base"},
		Name:       ptr("acme-thing-end"),
		Min:        ptrInt32(1),
		Max:        ptrInt32(2),
		Attributes: StringMap{"base": "x"},
		Score:      ptrFloat64(2),
		Kind:       ptrKind(Kind("alpha")),
	}
}

func TestConditionsAccept(t *testing.T) {
	if err := validInput().ValidateConditions(); err != nil {
		t.Fatalf("valid input: %v", err)
	}
}

func TestConditionsReject(t *testing.T) {
	start, end := times()
	label := "label"
	short := "short"
	name := "acme-thing-end"
	one := int32(1)
	two := int32(2)
	attrs := StringMap{"base": "x"}
	cases := []struct {
		name string
		in   *In
		code string
		msg  string
	}{
		{"start before end", &In{Start: &end, End: &start, Label: &label, Notes: &short, Tags: StringList{"base"}, Name: &name, Min: &one, Max: &two, Attributes: attrs, Score: ptrFloat64(2), Kind: ptrKind(Kind("alpha"))}, "condition.StartBeforeEnd", "The start time must be strictly less than the end time"},
		{"label present", &In{Start: &start, End: &end, Notes: &short, Tags: StringList{"base"}, Name: &name, Min: &one, Max: &two, Attributes: attrs, Score: ptrFloat64(2), Kind: ptrKind(Kind("alpha"))}, "condition.HasLabel", "A label is required"},
		{"short notes", &In{Start: &start, End: &end, Label: &label, Notes: ptr("too long"), Tags: StringList{"base"}, Name: &name, Min: &one, Max: &two, Attributes: attrs, Score: ptrFloat64(2), Kind: ptrKind(Kind("alpha"))}, "condition.ShortNotes", "Notes must be short"},
		{"tags contain", &In{Start: &start, End: &end, Label: &label, Notes: &short, Tags: StringList{"other"}, Name: &name, Min: &one, Max: &two, Attributes: attrs, Score: ptrFloat64(2), Kind: ptrKind(Kind("alpha"))}, "condition.TagsContain", "Tags must contain the base tag"},
		{"name shape", &In{Start: &start, End: &end, Label: &label, Notes: &short, Tags: StringList{"base"}, Name: ptr("wrong"), Min: &one, Max: &two, Attributes: attrs, Score: ptrFloat64(2), Kind: ptrKind(Kind("alpha"))}, "condition.NameShape", "The name must begin with acme- and end with -end"},
		{"min before max", &In{Start: &start, End: &end, Label: &label, Notes: &short, Tags: StringList{"base"}, Name: &name, Min: &two, Max: &one, Attributes: attrs, Score: ptrFloat64(2), Kind: ptrKind(Kind("alpha"))}, "condition.MinBeforeMax", "min must be less than max"},
		{"has attr", &In{Start: &start, End: &end, Label: &label, Notes: &short, Tags: StringList{"base"}, Name: &name, Min: &one, Max: &two, Attributes: StringMap{"other": "x"}, Score: ptrFloat64(2), Kind: ptrKind(Kind("alpha"))}, "condition.HasAttr", "attributes must contain the base key"},
		{"kind prefix", &In{Start: &start, End: &end, Label: &label, Notes: &short, Tags: StringList{"base"}, Name: &name, Min: &one, Max: &two, Attributes: attrs, Score: ptrFloat64(2), Kind: ptrKind(Kind("beta"))}, "condition.KindPrefix", "the kind must start with al"},
		{"score above", &In{Start: &start, End: &end, Label: &label, Notes: &short, Tags: StringList{"base"}, Name: &name, Min: &one, Max: &two, Attributes: attrs, Score: ptrFloat64(1), Kind: ptrKind(Kind("alpha"))}, "condition.ScoreAbove", "the score must be above 1.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.ValidateConditions()
			if err == nil {
				t.Fatal("want a condition failure")
			}
			errs := condErrors(t, err)
			if len(errs.Errors) != 1 {
				t.Fatalf("errors = %+v, want 1", errs.Errors)
			}
			if errs.Errors[0].Code != tc.code || errs.Errors[0].Message != tc.msg {
				t.Errorf("error = {%s %q}, want {%s %q}", errs.Errors[0].Code, errs.Errors[0].Message, tc.code, tc.msg)
			}
		})
	}
}

func TestConditionsMultipleFailures(t *testing.T) {
	start, end := times()
	in := &In{Start: &end, End: &start}
	errs := condErrors(t, in.ValidateConditions())
	codes := map[string]bool{}
	for _, e := range errs.Errors {
		codes[e.Code] = true
	}
	for _, want := range []string{"condition.StartBeforeEnd", "condition.HasLabel", "condition.TagsContain", "condition.NameShape", "condition.MinBeforeMax", "condition.HasAttr", "condition.ScoreAbove", "condition.KindPrefix"} {
		if !codes[want] {
			t.Errorf("missing %s in %+v", want, errs.Errors)
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "types", "conditions_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	runGo(t, dir, "test", "-run", "TestConditions", "./types")
}

func TestConditionGenerationRejectsUnsupportedExpression(t *testing.T) {
	t.Parallel()
	m := assembleContractSources(t, smithySource(`$version: "2.0"
namespace tdd

use smithy.contracts#conditions

service S { operations: [Op] }

operation Op { input: In }

@conditions({
    BadFilter: {
        documentation: "filters are unsupported"
        expression: "items[?length(@) > @@1@@]"
    }
})
structure In {
    items: StringList
}

list StringList {
    member: String
}
`))
	_, _, err := runGenerator(t, m, model.MustShapeID("tdd#S"), "example.com/contract", nil)
	if err == nil {
		t.Fatal("Generate succeeded, want a condition error")
	}
	for _, want := range []string{"BadFilter", "items[?length(@) > `1`]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestConditionGenerationRejectsUnsupportedShape(t *testing.T) {
	t.Parallel()
	m := assembleContractSources(t, smithySource(`$version: "2.0"
namespace tdd

use smithy.contracts#conditions

service S { operations: [Op] }

operation Op { input: In }

@conditions({
    NoKeyword: {
        documentation: "The name must not contain id"
        expression: "!contains(@, 'id')"
    }
})
string Name

structure In {
    name: Name
}
`))
	_, _, err := runGenerator(t, m, model.MustShapeID("tdd#S"), "example.com/contract", nil)
	if err == nil {
		t.Fatal("Generate succeeded, want an unsupported-shape error")
	}
	for _, want := range []string{"NoKeyword", "tdd#Name", "conditions on string shapes are not supported"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestEnforceContractsOption(t *testing.T) {
	t.Parallel()
	m := assembleContractSources(t, smithySource(`$version: "2.0"
namespace tdd

use smithy.contracts#conditions
use gosmithy.protocols#httpJson

@httpJson
service S { operations: [Op] }

@http(method: "POST", uri: "/op")
operation Op { input: In }

@conditions({
    HasLabel: {
        documentation: "A label is required"
        expression: "label != @@null@@"
    }
})
structure In {
    label: String
}
`))
	files, diags, err := runProtocolGenerator(t, m, model.MustShapeID("tdd#S"), "example.com/contract")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	requireNoGeneratorDanger(t, diags)
	if !strings.Contains(serverSource(t, files), "input.ValidateConditions()") {
		t.Error("server does not call ValidateConditions by default")
	}

	req := &codegen.Request{
		Model:    m,
		Service:  model.MustShapeID("tdd#S"),
		Version:  model.V2_0,
		Protocol: &codegen.Protocol{ID: httpjson.ID},
		Target:   codegen.Target{Name: GeneratorName, Generators: []string{GeneratorName}},
		Options:  map[string]string{"module": "example.com/contract", "useOptionals": "false", "goMod": "true", "enforceContracts": "false"},
	}
	resp, err := New().Generate(context.Background(), req)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if strings.Contains(serverSource(t, resp.Files), "input.ValidateConditions()") {
		t.Error("server calls ValidateConditions despite enforceContracts=false")
	}
}

func serverSource(t *testing.T, files []codegen.File) string {
	t.Helper()
	for _, file := range files {
		if file.Path == "server.go" {
			return string(file.Content)
		}
	}
	t.Fatal("server.go not generated")
	return ""
}

func TestGeneratedConditionsUseOptionals(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	m := assembleContractSources(t, smithySource(`$version: "2.0"
namespace tdd

use smithy.contracts#conditions

service S { operations: [Op] }

operation Op { input: In }

@conditions({
    HasLabel: {
        documentation: "A label is required"
        expression: "label != @@null@@"
    }
    NameShape: {
        documentation: "The name must begin with acme-"
        expression: "starts_with(name, 'acme-')"
    }
    ShortNotes: {
        documentation: "Notes must be short"
        expression: "length(notes) <= @@5@@"
    }
})
structure In {
    label: String
    notes: String
    name: String

    names: Names
    pair: Pair
}

@conditions({
    Same: {
        documentation: "a and b must be equal"
        expression: "a == b"
    }
})
structure Pair {
    a: String
    b: String
}

@conditions({
    NonEmpty: {
        documentation: "The list must not be empty"
        expression: "length(@) > @@0@@"
    }
})
list Names {
    member: String
}
`))
	files, diags, err := runGenerator(t, m, model.MustShapeID("tdd#S"), "example.com/contract", map[string]string{"useOptionals": "true"})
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

func condErrors(t *testing.T, err error) smithy.ValidationErrors {
	t.Helper()
	errs, ok := err.(smithy.ValidationErrors)
	if !ok {
		t.Fatalf("error type = %T, want smithy.ValidationErrors", err)
	}
	return errs
}

func TestConditionsOptionalAccept(t *testing.T) {
	in := &In{
		Label: NewOptional("label"),
		Notes: NewOptional("short"),
		Name:  NewOptional("acme-thing"),
		Names: Names{"a"},
		Pair:  &Pair{A: NewOptional("x"), B: NewOptional("x")},
	}
	if err := in.ValidateConditions(); err != nil {
		t.Fatalf("valid input: %v", err)
	}
	if err := (Names{"a"}).ValidateConditions(); err != nil {
		t.Fatalf("non-empty list: %v", err)
	}
}

func TestConditionNullEquality(t *testing.T) {
	if err := (&Pair{}).ValidateConditions(); err != nil {
		t.Fatalf("both absent: %v", err)
	}
	if err := (&Pair{A: NewOptional("x")}).ValidateConditions(); err == nil {
		t.Fatal("want a mismatch when only one value is present")
	}
	if err := (&Pair{A: NewOptional("x"), B: NewOptional("x")}).ValidateConditions(); err != nil {
		t.Fatalf("equal values: %v", err)
	}
	if err := (&Pair{A: NewOptional("x"), B: NewOptional("y")}).ValidateConditions(); err == nil {
		t.Fatal("want a mismatch for different values")
	}
}

func TestConditionsOptionalReject(t *testing.T) {
	in := &In{}
	errs := condErrors(t, in.ValidateConditions())
	codes := map[string]bool{}
	for _, e := range errs.Errors {
		codes[e.Code] = true
	}
	for _, want := range []string{"condition.HasLabel", "condition.NameShape", "condition.ShortNotes"} {
		if !codes[want] {
			t.Errorf("missing %s in %+v", want, errs.Errors)
		}
	}
	listErrs := condErrors(t, Names{}.ValidateConditions())
	if len(listErrs.Errors) != 1 || listErrs.Errors[0].Code != "condition.NonEmpty" {
		t.Errorf("list errors = %+v, want condition.NonEmpty", listErrs.Errors)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "types", "conditions_optional_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	runGo(t, dir, "test", "-run", "TestConditionsOptional", "./types")
}

func conditionErrorModel(expression string) string {
	return smithySource(fmt.Sprintf(`$version: "2.0"
namespace tdd

use smithy.contracts#conditions

service S { operations: [Op] }

operation Op { input: In }

@conditions({
    Check: {
        documentation: "check documentation"
        expression: %q
    }
})
structure In {
    name: String
    start: Timestamp
}
`, expression))
}

func TestConditionTypeErrors(t *testing.T) {
	cases := []struct {
		name       string
		expression string
		want       string
	}{
		{"missing field", "missing == 'x'", `field "missing" does not exist`},
		{"non boolean", "name", "must return a boolean"},
		{"incompatible types", "name < start", "cannot compare string and timestamp"},
		{"unknown function", "has(name, 'x')", "not a standard JMESPath function"},
		{"root syntax", "$ == 'x'", "root expressions are not standard"},
		{"arithmetic", "`1` + `2`", "arithmetic expressions are not standard"},
		{"array literal", "`[1, 2]` == `[1, 2]`", "unsupported literal value"},
		{"null ordering", "name < `null`", "cannot order a null value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := assembleContractSources(t, conditionErrorModel(tc.expression))
			_, _, err := runGenerator(t, m, model.MustShapeID("tdd#S"), "example.com/contract", nil)
			if err == nil {
				t.Fatal("Generate succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
			if !strings.Contains(err.Error(), "Check") {
				t.Errorf("error %q does not name the condition", err)
			}
		})
	}
}

func TestConditionOnMemberRejected(t *testing.T) {
	m := assembleContractSources(t, smithySource(`$version: "2.0"
namespace tdd

use smithy.contracts#conditions

service S { operations: [Op] }

operation Op { input: In }

structure In {
    @conditions({
        Check: {
            documentation: "check documentation"
            expression: "@ != @@null@@"
        }
    })
    name: String
}
`))
	_, _, err := runGenerator(t, m, model.MustShapeID("tdd#S"), "example.com/contract", nil)
	if err == nil || !strings.Contains(err.Error(), "members") {
		t.Fatalf("Generate error = %v, want a member conditions error", err)
	}
}

func TestConditionOnUnionRejected(t *testing.T) {
	m := assembleContractSources(t, smithySource(`$version: "2.0"
namespace tdd

use smithy.contracts#conditions

service S { operations: [Op] }

operation Op { input: In }

@conditions({
    Check: {
        documentation: "check documentation"
        expression: "@ != @@null@@"
    }
})
union Choice {
    a: String
}

structure In {
    choice: Choice
}
`))
	_, _, err := runGenerator(t, m, model.MustShapeID("tdd#S"), "example.com/contract", nil)
	if err == nil || !strings.Contains(err.Error(), "conditions on union shapes are not supported") {
		t.Fatalf("Generate error = %v, want a union conditions error", err)
	}
}
