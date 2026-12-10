package model_test

import (
	"testing"

	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/model"
)

func TestParseContracts(t *testing.T) {
	f, err := model.ParseContracts()
	if err != nil {
		t.Fatal(err)
	}
	if f.Namespace != "smithy.contracts" {
		t.Fatalf("namespace = %q, want smithy.contracts", f.Namespace)
	}
}

func TestShapeConditions(t *testing.T) {
	contracts, err := model.ParseContracts()
	if err != nil {
		t.Fatal(err)
	}
	file, err := idl.ParseWithOptions("test.smithy", `$version: "2.0"
namespace example

use smithy.contracts#conditions

@conditions({
    Zeta: {
        documentation: "z doc"
        expression: "name != 'x'"
    }
    Alpha: {
        documentation: "a doc"
        expression: "name != 'y'"
    }
})
structure In {
    name: String
}
`, idl.Options{Version: idl.V2_1, DefaultVersion: idl.V2_0})
	if err != nil {
		t.Fatal(err)
	}
	m, err := model.Assemble([]*idl.File{contracts, file}, model.Options{})
	if err != nil {
		t.Fatal(err)
	}
	shape, ok := m.Shape(model.MustShapeID("example#In"))
	if !ok {
		t.Fatal("In shape not found")
	}
	conditions := shape.Conditions()
	if len(conditions) != 2 {
		t.Fatalf("conditions = %+v, want 2", conditions)
	}
	if conditions[0].Name != "Alpha" || conditions[1].Name != "Zeta" {
		t.Errorf("condition order = %s, %s, want Alpha, Zeta", conditions[0].Name, conditions[1].Name)
	}
	if conditions[1].Expression != "name != 'x'" || conditions[1].Documentation != "z doc" {
		t.Errorf("Zeta = %+v", conditions[1])
	}
}
