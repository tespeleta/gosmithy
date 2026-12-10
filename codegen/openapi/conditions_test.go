package openapi

import (
	"strings"
	"testing"

	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/model"
	"github.com/tespeleta/gosmithy/protocol/httpjson"
)

func assembleConditionsModel(t *testing.T) *model.Model {
	t.Helper()
	file, err := idl.ParseWithOptions("conditions.smithy", `$version: "2.0"
namespace tdd

use smithy.contracts#conditions
use gosmithy.protocols#httpJson

@httpJson
service S { operations: [Op] }

@http(method: "POST", uri: "/op")
operation Op { input: In }

@conditions({
    Approved: {
        documentation: "The filter must be approved"
        expression: "status == 'APPROVED'"
    }
    HasName: {
        documentation: "The filter needs a name"
        expression: "name != ''"
    }
})
structure Filter {
    name: String
    status: String
}

@conditions({
    InputName: {
        documentation: "The input name must not be y"
        expression: "name != 'y'"
    }
})
structure In {
    @conditions({
        MemberCondition: {
            documentation: "The member must not be x"
            expression: "@ != 'x'"
        }
    })
    name: String

    filter: Filter
}
`, idl.Options{Version: idl.V2_1, DefaultVersion: idl.V2_0})
	if err != nil {
		t.Fatal(err)
	}
	contracts, err := model.ParseContracts()
	if err != nil {
		t.Fatal(err)
	}
	definition, err := httpjson.Definition()
	if err != nil {
		t.Fatal(err)
	}
	m, err := model.Assemble([]*idl.File{file, contracts, definition}, model.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestConditionsExtension(t *testing.T) {
	m := assembleConditionsModel(t)
	doc, diagnostics := Build(requestFor(m, "tdd#S"))
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == model.SeverityDanger {
			t.Fatalf("unexpected danger: %s", diagnostic.String())
		}
	}
	filter := doc.Components.Schemas["Filter"]
	if filter == nil {
		t.Fatal("Filter component not found")
	}
	if len(filter.Conditions) != 2 {
		t.Fatalf("conditions = %+v, want 2", filter.Conditions)
	}
	if filter.Conditions[0].Name != "Approved" || filter.Conditions[0].Expression != "status == 'APPROVED'" {
		t.Errorf("first condition = %+v", filter.Conditions[0])
	}
	if filter.Conditions[0].Documentation != "The filter must be approved" {
		t.Errorf("documentation = %q", filter.Conditions[0].Documentation)
	}

	path := doc.Paths["/op"]
	if path == nil || path.Post == nil || path.Post.RequestBody == nil {
		t.Fatal("request body not found")
	}
	body := path.Post.RequestBody.Content["application/json"].Schema
	if len(body.Conditions) != 1 || body.Conditions[0].Name != "InputName" {
		t.Errorf("input conditions = %+v, want InputName", body.Conditions)
	}
	member := body.Properties["name"]
	if member == nil || len(member.Conditions) != 1 || member.Conditions[0].Name != "MemberCondition" {
		t.Errorf("member conditions = %+v, want MemberCondition", member)
	}

	data, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"x-gosmithy-conditions"`) {
		t.Error("OpenAPI JSON does not contain x-gosmithy-conditions")
	}
}
