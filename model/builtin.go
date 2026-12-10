package model

import (
	"fmt"

	"github.com/tespeleta/gosmithy/idl"
	"github.com/tespeleta/gosmithy/internal/smithydefs"
)

// BuiltinProtocolsPath is the source filename used for the embedded protocol
// trait definitions.
const BuiltinProtocolsPath = smithydefs.ProtocolsPath

// ProtocolsIdxTrait is the shape ID of the member index trait.
var ProtocolsIdxTrait = MustShapeID("smithy.protocols#idx")

// parseBuiltinTraits parses the embedded smithy-protocol-traits subset.
func parseBuiltinTraits() (*idl.File, error) {
	f, err := smithydefs.Protocols()
	if err != nil {
		return nil, fmt.Errorf("model: parsing built-in protocol traits: %w", err)
	}
	return f, nil
}

// definesProtocolsIdx reports whether the user model defines
// smithy.protocols#idx itself. A user definition wins over the built-in one.
func definesProtocolsIdx(files []*idl.File) bool {
	for _, f := range files {
		if f == nil {
			continue
		}
		for _, stmt := range f.Shapes {
			s, ok := stmt.(*idl.ShapeStmt)
			if !ok {
				continue
			}
			id, err := ParseShapeID(s.ID)
			if err != nil {
				continue
			}
			if id == ProtocolsIdxTrait {
				return true
			}
			if !id.IsAbsolute() && f.Namespace == "smithy.protocols" && id.Name == "idx" {
				return true
			}
		}
	}
	return false
}
