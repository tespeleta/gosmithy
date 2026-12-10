package docs

import (
	"context"
	"strings"
	"testing"

	"github.com/tespeleta/gosmithy/codegen"
	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/model"
	"github.com/tespeleta/gosmithy/protocol/httpjson"
)

func TestMarkdownShowsConditions(t *testing.T) {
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
	req := &codegen.Request{
		Model:    m,
		Service:  model.MustShapeID("tdd#S"),
		Protocol: &codegen.Protocol{ID: httpjson.ID},
		Target:   codegen.Target{Name: "docs:markdown", Generators: []string{"docs:markdown"}},
	}
	response, err := New().Generate(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Files) != 1 {
		t.Fatalf("files = %d, want 1", len(response.Files))
	}
	md := string(response.Files[0].Content)
	for _, want := range []string{
		"**Conditions:**",
		"`Approved`: `status == 'APPROVED'`",
		"The filter must be approved",
		"`HasName`: `name != ''`",
		"The filter needs a name",
		"MemberCondition",
		"The member must not be x",
		"`InputName`: `name != 'y'`",
		"The input name must not be y",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown does not contain %q", want)
		}
	}
}
