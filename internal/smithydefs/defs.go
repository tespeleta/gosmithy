// Package smithydefs embeds the Smithy package definitions shipped with
// gosmithy.
package smithydefs

import (
	_ "embed"
	"fmt"

	"github.com/tespeleta/gosmithy/idl"
)

//go:embed prelude.smithy
var preludeSource string

//go:embed protocols.smithy
var protocolsSource string

//go:embed contracts.smithy
var contractsSource string

//go:embed httpjson.smithy
var httpjsonSource string

// Source filenames used for embedded shapes.
const (
	PreludePath   = "smithy.api.prelude.smithy"
	ProtocolsPath = "smithy.protocols.builtin.smithy"
	ContractsPath = "smithy.contracts.builtin.smithy"
	HTTPJSONPath  = "gosmithy.protocols.smithy"
)

// Namespaces of the embedded packages.
const (
	PreludeNamespace   = "smithy.api"
	ProtocolsNamespace = "smithy.protocols"
	ContractsNamespace = "smithy.contracts"
	HTTPJSONNamespace  = "gosmithy.protocols"
)

// Prelude parses the embedded Smithy prelude.
func Prelude() (*idl.File, error) {
	return parse(PreludePath, preludeSource, PreludeNamespace, idl.Options{DefaultVersion: idl.V2_0})
}

// Protocols parses the embedded protocol trait definitions.
func Protocols() (*idl.File, error) {
	return parse(ProtocolsPath, protocolsSource, ProtocolsNamespace, idl.Options{DefaultVersion: idl.V2_0})
}

// Contracts parses the embedded contract trait definitions.
func Contracts() (*idl.File, error) {
	return parse(ContractsPath, contractsSource, ContractsNamespace, idl.Options{DefaultVersion: idl.V2_0})
}

// HTTPJSON parses the embedded HTTP+JSON protocol definition.
func HTTPJSON() (*idl.File, error) {
	return parse(HTTPJSONPath, httpjsonSource, HTTPJSONNamespace, idl.Options{
		Version:        idl.V2_1,
		DefaultVersion: idl.V2_0,
	})
}

func parse(path, source, namespace string, opts idl.Options) (*idl.File, error) {
	f, err := idl.ParseWithOptions(path, source, opts)
	if err != nil {
		return nil, fmt.Errorf("smithydefs: parsing %s: %w", path, err)
	}
	if f.Namespace != namespace {
		return nil, fmt.Errorf("smithydefs: %s has namespace %q, want %q", path, f.Namespace, namespace)
	}
	return f, nil
}
