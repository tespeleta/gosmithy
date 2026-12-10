package model

import (
	_ "embed"
	"fmt"

	"github.com/tespeleta/gosmithy/idl"
)

// contractsSource is the upstream smithy-contract-traits definition (Apache-2.0).
//
//go:embed contracts.smithy
var contractsSource string

// ContractsPath is the source filename used for the embedded contract traits.
const ContractsPath = "smithy.contracts.builtin.smithy"

// ContractsNamespace is the namespace of the embedded contract traits.
const ContractsNamespace = "smithy.contracts"

// ParseContracts parses the embedded contract trait definitions.
func ParseContracts() (*idl.File, error) {
	f, err := idl.ParseWithOptions(ContractsPath, contractsSource, idl.Options{
		DefaultVersion: idl.V2_0,
	})
	if err != nil {
		return nil, fmt.Errorf("model: parsing built-in contract traits: %w", err)
	}
	if f.Namespace != ContractsNamespace {
		return nil, fmt.Errorf("model: built-in contract traits have namespace %q, want %q", f.Namespace, ContractsNamespace)
	}
	return f, nil
}
