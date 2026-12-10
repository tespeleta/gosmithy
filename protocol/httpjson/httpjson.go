// Package httpjson defines gosmithy.protocols#httpJson, the generic HTTP+JSON
// protocol implemented by gosmithy, and its optional relaxedInput extension.
//
// The protocol is defined in Smithy IDL under internal/smithydefs and embedded
// in the binary so that the generator can load it when the protocol is
// selected. It deliberately depends only on traits from the Smithy prelude; no
// AWS traits or conventions are involved.
package httpjson

import (
	"fmt"

	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/internal/smithydefs"
	"github.com/tespeleta/gosmithy/model"
)

// TraitID is the absolute shape ID of the protocol trait.
const TraitID = "gosmithy.protocols#httpJson"

// ID is the parsed protocol trait shape ID.
var ID = model.MustShapeID(TraitID)

// RelaxedInputTraitID is the shape ID of the gosmithy trait that relaxes JSON
// input decoding for a service or a member.
const RelaxedInputTraitID = "gosmithy.protocols#relaxedInput"

// RelaxedInputTrait is the parsed relaxed-input trait shape ID.
var RelaxedInputTrait = model.MustShapeID(RelaxedInputTraitID)

// DefinitionFile is the synthetic filename of the embedded protocol model.
const DefinitionFile = smithydefs.HTTPJSONPath

// Definition parses and returns the embedded protocol model.
func Definition() (*idl.File, error) {
	file, err := smithydefs.HTTPJSON()
	if err != nil {
		return nil, fmt.Errorf("httpjson: parsing the embedded protocol definition: %w", err)
	}
	return file, nil
}

// Is reports whether id names this protocol.
func Is(id model.ShapeID) bool { return id == ID }
