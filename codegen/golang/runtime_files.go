package golang

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

// runtimeTemplates holds the sources copied into a generated module's
// internal/smithy package.
//
//go:embed runtime/smithy/*.go
var runtimeTemplates embed.FS

// runtimeFiles returns the runtime files for model-only generation.
func runtimeFiles() (map[string][]byte, error) {
	return runtimeFilesFor(false)
}

// runtimeFilesFor returns the runtime files to emit, keyed by output path
// relative to the generated module root, for example
// "internal/smithy/validate.go".
//
// The JSON and timestamp helpers are always included because generated type
// codecs use them. The HTTP protocol helpers are included only when protocol
// is true. Relaxed numeric helpers are added separately by relaxedRuntimeFiles
// so that generated output for models without relaxed members is unchanged.
func runtimeFilesFor(protocol bool) (map[string][]byte, error) {
	entries, err := fs.ReadDir(runtimeTemplates, "runtime/smithy")
	if err != nil {
		return nil, fmt.Errorf("golang: reading runtime templates: %w", err)
	}
	out := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if entry.Name() == "http.go" && !protocol {
			continue
		}
		if entry.Name() == "relaxed.go" {
			continue
		}
		if strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		data, err := fs.ReadFile(runtimeTemplates, "runtime/smithy/"+entry.Name())
		if err != nil {
			return nil, fmt.Errorf("golang: reading %s: %w", entry.Name(), err)
		}
		out["internal/smithy/"+entry.Name()] = data
	}
	return out, nil
}

// relaxedRuntimeFiles returns the runtime file with the relaxed numeric
// decoders. It is emitted only when the service uses relaxed input for a
// numeric member.
func relaxedRuntimeFiles() (map[string][]byte, error) {
	data, err := fs.ReadFile(runtimeTemplates, "runtime/smithy/relaxed.go")
	if err != nil {
		return nil, fmt.Errorf("golang: reading relaxed.go: %w", err)
	}
	return map[string][]byte{"internal/smithy/relaxed.go": data}, nil
}
