package golang

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/tespeleta/gosmithy/codegen"
	"github.com/tespeleta/gosmithy/codegen/openapi"
	"github.com/tespeleta/gosmithy/model"
	"github.com/tespeleta/gosmithy/protocol/httpjson"
	"github.com/tespeleta/gosmithy/validation"
)

// TestGoAndOpenAPIDescribeTheSameConstraints compares Go and OpenAPI constraints.
// Both outputs are built from the same model.
// A rule added to one side only fails this test.
func TestGoAndOpenAPIDescribeTheSameConstraints(t *testing.T) {
	t.Parallel()
	m := assembleProtocolSources(t, `$version: "2.0"
namespace tdd

use gosmithy.protocols#httpJson

@httpJson
service S { operations: [Op] }

@http(method: "POST", uri: "/op")
operation Op { input: In }

@length(min: 1, max: 4)
@pattern("^[A-Z]+$")
string Name

list StringList {
    member: String
}

map StringMap {
    key: String
    value: String
}

enum Kind {
    @enumValue("a")
    A

    @enumValue("b")
    B
}

structure In {
    @required
    @length(min: 2, max: 5)
    @pattern("^[a-z]+$")
    label: String

    inherited: Name

    @length(min: 2, max: 6)
    @pattern("^[a-z]+$")
    name: Name

    @length(min: 1, max: 8)
    payload: Blob

    @length(min: 1, max: 3)
    @uniqueItems
    tags: StringList

    @length(min: 1, max: 2)
    attributes: StringMap

    @range(min: 1, max: 10)
    count: Integer

    @required
    kind: Kind
}
`)
	service := model.MustShapeID("tdd#S")

	doc, diagnostics := openapi.Build(&codegen.Request{
		Model:    m,
		Service:  service,
		Protocol: &codegen.Protocol{ID: httpjson.ID},
	})
	for _, d := range diagnostics {
		if d.Severity == validation.Danger {
			t.Fatalf("openapi danger: %s", d.String())
		}
	}
	schema := requestBodySchema(t, doc)

	files, diags, err := runGenerator(t, m, service, "example.com/contract", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	requireNoGeneratorDanger(t, diags)
	goSource := generatedFile(t, files, "types/validate.go")

	in, ok := m.Shape(model.MustShapeID("tdd#In"))
	if !ok {
		t.Fatal("In shape not found")
	}
	for _, member := range in.Members {
		target, ok := m.Shape(member.Target)
		if !ok {
			t.Fatalf("member %s target not found", member.ID)
		}
		name := wireName(member)
		prop := schema.Properties[name]
		if prop == nil {
			t.Fatalf("OpenAPI has no property %q for %s", name, member.ID)
		}
		c := model.EffectiveConstraints(m, member, target)

		if member.Required() {
			if !containsString(schema.Required, name) {
				t.Errorf("OpenAPI does not require %q", name)
			}
			requireGoCheck(t, goSource, member.ID.Member, "required")
		}

		switch target.Type {
		case model.TypeString, model.TypeBlob:
			requireLength(t, prop.MinLength, c.LengthMin, member, "minLength")
			requireLength(t, prop.MaxLength, c.LengthMax, member, "maxLength")
			if target.Type == model.TypeString {
				requirePattern(t, prop.Pattern, c.Pattern, member)
				if c.Pattern != nil {
					requireGoLine(t, goSource, member.ID.Member, `"string.pattern"`, strconv.Quote(*c.Pattern))
				}
			}
			requireGoLength(t, goSource, member.ID.Member, target.Type, c)
		case model.TypeList, model.TypeSet:
			requireLength(t, prop.MinItems, c.LengthMin, member, "minItems")
			requireLength(t, prop.MaxItems, c.LengthMax, member, "maxItems")
			if prop.UniqueItems != c.UniqueItems {
				t.Errorf("%s uniqueItems = %v, want %v", member.ID, prop.UniqueItems, c.UniqueItems)
			}
			requireGoLength(t, goSource, member.ID.Member, target.Type, c)
			if c.UniqueItems {
				requireGoCheck(t, goSource, member.ID.Member, "list.uniqueItems")
			}
		case model.TypeMap:
			requireLength(t, prop.MinProperties, c.LengthMin, member, "minProperties")
			requireLength(t, prop.MaxProperties, c.LengthMax, member, "maxProperties")
			requireGoLength(t, goSource, member.ID.Member, target.Type, c)
		default:
			requireRange(t, prop.Min, c.RangeMin, member, "minimum")
			requireRange(t, prop.Max, c.RangeMax, member, "maximum")
			requireGoRange(t, goSource, member.ID.Member, c)
		}

		if isEnumLike(target) {
			enumSchema := resolveSchema(t, doc, prop)
			values := enumValuesString(enumSchema.Enum)
			wantValues := strings.Join(modelEnumValues(target), ", ")
			if values != wantValues {
				t.Errorf("%s OpenAPI enum = %q, want %q", member.ID, values, wantValues)
			}
			requireGoLine(t, goSource, member.ID.Member, `"enum.invalid"`, `"values": `+strconv.Quote(values))
		}
	}
}

func requestBodySchema(t *testing.T, doc *openapi.Document) *openapi.Schema {
	t.Helper()
	path := doc.Paths["/op"]
	if path == nil || path.Post == nil || path.Post.RequestBody == nil {
		t.Fatal("OpenAPI has no POST /op request body")
	}
	media := path.Post.RequestBody.Content["application/json"]
	if media == nil || media.Schema == nil {
		t.Fatal("OpenAPI request body has no application/json schema")
	}
	return media.Schema
}

func resolveSchema(t *testing.T, doc *openapi.Document, schema *openapi.Schema) *openapi.Schema {
	t.Helper()
	const prefix = "#/components/schemas/"
	if schema.Ref == "" {
		return schema
	}
	name := strings.TrimPrefix(schema.Ref, prefix)
	resolved, ok := doc.Components.Schemas[name]
	if !ok {
		t.Fatalf("OpenAPI schema ref %q not found", schema.Ref)
	}
	return resolved
}

func generatedFile(t *testing.T, files []codegen.File, path string) string {
	t.Helper()
	for _, file := range files {
		if file.Path == path {
			return string(file.Content)
		}
	}
	t.Fatalf("generated file %q not found", path)
	return ""
}

func wireName(member *model.Shape) string {
	if jsonName, ok := member.JSONName(); ok && jsonName != "" {
		return jsonName
	}
	return member.ID.Member
}

func modelEnumValues(shape *model.Shape) []string {
	values := make([]string, 0, len(shape.Members))
	for _, member := range shape.Members {
		value, ok := member.EnumValue()
		if !ok {
			continue
		}
		text, ok := value.AsString()
		if !ok {
			continue
		}
		values = append(values, text)
	}
	return values
}

func enumValuesString(values []interface{}) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, fmt.Sprint(value))
	}
	return strings.Join(parts, ", ")
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func requireLength(t *testing.T, got, want *int, member *model.Shape, keyword string) {
	t.Helper()
	switch {
	case want == nil && got != nil:
		t.Errorf("%s OpenAPI %s = %d, want absent", member.ID, keyword, *got)
	case want != nil && got == nil:
		t.Errorf("%s OpenAPI %s is absent, want %d", member.ID, keyword, *want)
	case want != nil && *got != *want:
		t.Errorf("%s OpenAPI %s = %d, want %d", member.ID, keyword, *got, *want)
	}
}

func requirePattern(t *testing.T, got string, want *string, member *model.Shape) {
	t.Helper()
	expected := ""
	if want != nil {
		expected = *want
	}
	if got != expected {
		t.Errorf("%s OpenAPI pattern = %q, want %q", member.ID, got, expected)
	}
}

func requireRange(t *testing.T, got *float64, want *model.RangeBound, member *model.Shape, keyword string) {
	t.Helper()
	switch {
	case want == nil && got != nil:
		t.Errorf("%s OpenAPI %s = %v, want absent", member.ID, keyword, *got)
	case want != nil && want.Value == nil:
		// Bounds that do not fit a float64 are not represented in OpenAPI.
	case want != nil && got == nil:
		t.Errorf("%s OpenAPI %s is absent, want %v", member.ID, keyword, *want.Value)
	case want != nil && *got != *want.Value:
		t.Errorf("%s OpenAPI %s = %v, want %v", member.ID, keyword, *got, *want.Value)
	}
}

func requireGoLength(t *testing.T, source, member string, typ model.ShapeType, c model.Constraints) {
	t.Helper()
	minCode, maxCode := goLengthCodes(typ)
	if c.LengthMin != nil {
		requireGoLine(t, source, member, strconv.Quote(minCode), fmt.Sprintf(`"min": %d`, *c.LengthMin))
	}
	if c.LengthMax != nil {
		requireGoLine(t, source, member, strconv.Quote(maxCode), fmt.Sprintf(`"max": %d`, *c.LengthMax))
	}
}

func goLengthCodes(typ model.ShapeType) (min, max string) {
	switch typ {
	case model.TypeString:
		return "string.minLength", "string.maxLength"
	case model.TypeBlob:
		return "blob.minLength", "blob.maxLength"
	case model.TypeList, model.TypeSet:
		return "list.minItems", "list.maxItems"
	case model.TypeMap:
		return "map.minProperties", "map.maxProperties"
	default:
		return "", ""
	}
}

func requireGoRange(t *testing.T, source, member string, c model.Constraints) {
	t.Helper()
	if c.RangeMin != nil {
		requireGoLine(t, source, member, `"number.minimum"`, `"min": `+strconv.Quote(rangeParam(c.RangeMin)))
	}
	if c.RangeMax != nil {
		requireGoLine(t, source, member, `"number.maximum"`, `"max": `+strconv.Quote(rangeParam(c.RangeMax)))
	}
}

func rangeParam(bound *model.RangeBound) string {
	if bound.Value == nil {
		return bound.Text
	}
	return strconv.FormatFloat(*bound.Value, 'g', -1, 64)
}

// requireGoCheck finds a generated line for member that carries code.
func requireGoCheck(t *testing.T, source, member, code string) {
	t.Helper()
	requireGoLine(t, source, member, strconv.Quote(code))
}

// requireGoLine finds a generated line with the member path and fragments.
func requireGoLine(t *testing.T, source, member string, fragments ...string) {
	t.Helper()
	for _, line := range strings.Split(source, "\n") {
		if !strings.Contains(line, strconv.Quote(member)) {
			continue
		}
		matched := true
		for _, fragment := range fragments {
			if !strings.Contains(line, fragment) {
				matched = false
				break
			}
		}
		if matched {
			return
		}
	}
	t.Errorf("generated Go has no check for %q with %v", member, fragments)
}
