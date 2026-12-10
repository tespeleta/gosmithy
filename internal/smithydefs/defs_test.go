package smithydefs

import (
	"testing"

	"github.com/tespeleta/gosmithy/idl"
)

func TestDefinitionsParse(t *testing.T) {
	cases := []struct {
		name      string
		namespace string
		parse     func() (*idl.File, error)
	}{
		{"prelude", PreludeNamespace, Prelude},
		{"protocols", ProtocolsNamespace, Protocols},
		{"contracts", ContractsNamespace, Contracts},
		{"httpjson", HTTPJSONNamespace, HTTPJSON},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file, err := tc.parse()
			if err != nil {
				t.Fatal(err)
			}
			if file.Namespace != tc.namespace {
				t.Errorf("namespace = %q, want %q", file.Namespace, tc.namespace)
			}
			if len(file.Shapes) == 0 {
				t.Error("definition has no shapes")
			}
		})
	}
}
