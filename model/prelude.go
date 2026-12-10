package model

import (
	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/internal/smithydefs"
)

// PreludePath is the filename used as the source location for prelude shapes.
const PreludePath = smithydefs.PreludePath

// PreludeNamespace is the namespace of the prelude model.
const PreludeNamespace = smithydefs.PreludeNamespace

// ParsePrelude parses the embedded prelude. It is exported for tests.
func ParsePrelude() (*idl.File, error) {
	return smithydefs.Prelude()
}
