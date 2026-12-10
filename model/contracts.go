package model

import (
	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/internal/smithydefs"
)

// ContractsPath is the source filename used for the embedded contract traits.
const ContractsPath = smithydefs.ContractsPath

// ContractsNamespace is the namespace of the embedded contract traits.
const ContractsNamespace = smithydefs.ContractsNamespace

// ParseContracts parses the embedded contract trait definitions.
func ParseContracts() (*idl.File, error) {
	return smithydefs.Contracts()
}
