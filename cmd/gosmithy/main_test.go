package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tespeleta/gosmithy/idl"
)

func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()

	runErr := fn()
	_ = w.Close()
	os.Stdout = old
	output := <-done
	_ = r.Close()
	return output, runErr
}

func TestValidateExitCodes(t *testing.T) {
	weather := filepath.Join("..", "..", "testdata", "weather.smithy")
	broken := filepath.Join("..", "..", "testdata", "broken.smithy")

	output, err := captureStdout(t, func() error {
		return run([]string{"validate", weather})
	})
	if err != nil {
		t.Fatalf("validate weather: %v", err)
	}
	if output != "" {
		t.Errorf("valid model produced output: %q", output)
	}

	output, err = captureStdout(t, func() error {
		return run([]string{"validate", broken})
	})
	var exit *exitError
	if !errors.As(err, &exit) || exit.code != 1 {
		t.Fatalf("validate broken error = %v, want exit 1", err)
	}
	if !strings.Contains(output, "DANGER") || !strings.Contains(output, "MissingShape") {
		t.Errorf("broken model output = %q", output)
	}
}

func TestValidateJSON(t *testing.T) {
	broken := filepath.Join("..", "..", "testdata", "broken.smithy")
	output, err := captureStdout(t, func() error {
		return run([]string{"validate", "--json", broken})
	})
	var exit *exitError
	if !errors.As(err, &exit) || exit.code != 1 {
		t.Fatalf("validate error = %v", err)
	}
	if !strings.Contains(output, `"id": "Model.UnresolvedShape"`) {
		t.Errorf("JSON output = %q", output)
	}
	if !strings.Contains(output, `"severity": "DANGER"`) {
		t.Errorf("JSON output = %q", output)
	}
}

func TestValidateSeverityFilter(t *testing.T) {
	// The broken model only has a DANGER event, so raising the threshold to
	// danger keeps it, while the JSON flag is orthogonal.
	broken := filepath.Join("..", "..", "testdata", "broken.smithy")
	_, err := captureStdout(t, func() error {
		return run([]string{"validate", "-min-severity", "danger", broken})
	})
	var exit *exitError
	if !errors.As(err, &exit) || exit.code != 1 {
		t.Fatalf("validate error = %v", err)
	}
}

func TestModelJSONIsDeterministic(t *testing.T) {
	weather := filepath.Join("..", "..", "testdata", "weather.smithy")
	first, err := captureStdout(t, func() error {
		return run([]string{"model", "--json", "-prelude=false", weather})
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		next, err := captureStdout(t, func() error {
			return run([]string{"model", "--json", "-prelude=false", weather})
		})
		if err != nil {
			t.Fatal(err)
		}
		if next != first {
			t.Fatalf("model JSON changed between runs")
		}
	}
	if !strings.Contains(first, `"example.weather#Weather"`) {
		t.Errorf("model JSON missing service: %.200s", first)
	}
	var decoded struct {
		Shapes map[string]any `json:"shapes"`
	}
	if err := json.Unmarshal([]byte(first), &decoded); err != nil {
		t.Fatalf("model JSON is invalid: %v", err)
	}
	for id := range decoded.Shapes {
		if strings.HasPrefix(id, "smithy.api#") {
			t.Errorf("model JSON includes prelude shape %s despite -prelude=false", id)
		}
	}
}

func TestParseFilesDefaultsToVersion2(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "loader", "valid", "main-test.smithy")
	files, err := parseFiles([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("parsed %d files", len(files))
	}
	if files[0].Version != idl.V2_0 {
		t.Errorf("default version = %s, want 2.0", files[0].Version)
	}
}

func TestValidateBuiltinProtocol(t *testing.T) {
	httpFixture := filepath.Join("..", "..", "testdata", "http.smithy")
	output, err := captureStdout(t, func() error {
		return run([]string{"validate", httpFixture})
	})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if output != "" {
		t.Errorf("output = %q, want none", output)
	}
}

func TestModelBuiltinProtocol(t *testing.T) {
	httpFixture := filepath.Join("..", "..", "testdata", "http.smithy")
	output, err := captureStdout(t, func() error {
		return run([]string{"model", "--json", "-prelude=false", httpFixture})
	})
	if err != nil {
		t.Fatalf("model: %v", err)
	}
	if !strings.Contains(output, `"gosmithy.protocols#httpJson":{}`) {
		t.Errorf("model JSON does not apply the protocol trait")
	}
	if !strings.Contains(output, `"smithy.api#protocolDefinition"`) {
		t.Errorf("model JSON does not include the protocol definition")
	}
}

func TestModelProtocolsFlag(t *testing.T) {
	weather := filepath.Join("..", "..", "testdata", "weather.smithy")
	output, err := captureStdout(t, func() error {
		return run([]string{"model", "--json", "-prelude=false", weather})
	})
	if err != nil {
		t.Fatalf("model: %v", err)
	}
	if !strings.Contains(output, `"gosmithy.protocols#httpJson"`) {
		t.Errorf("built-in protocol definition was not assembled")
	}

	output, err = captureStdout(t, func() error {
		return run([]string{"model", "--json", "-prelude=false", "-protocols=false", weather})
	})
	if err != nil {
		t.Fatalf("model -protocols=false: %v", err)
	}
	if strings.Contains(output, "gosmithy.protocols#") {
		t.Errorf("-protocols=false still assembled the protocol definition")
	}
}

func TestValidateBuiltinProtocolTrait(t *testing.T) {
	path := filepath.Join(t.TempDir(), "service.smithy")
	src := `$version: "2.0"
namespace example.absolute

@gosmithy.protocols#httpJson
service Svc {
    version: "1.0.0"
    operations: []
}
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	output, err := captureStdout(t, func() error {
		return run([]string{"validate", path})
	})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if output != "" {
		t.Errorf("output = %q, want none", output)
	}
}

func TestModelProtocolsFalseKeepsBuiltinIdx(t *testing.T) {
	path := filepath.Join(t.TempDir(), "indexed.smithy")
	src := `$version: "2.1"
namespace example

structure S {
    1. value: String
}
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	output, err := captureStdout(t, func() error {
		return run([]string{"model", "--json", "-prelude=false", "-protocols=false", path})
	})
	if err != nil {
		t.Fatalf("model: %v", err)
	}
	if !strings.Contains(output, `"smithy.protocols#idx"`) {
		t.Errorf("-protocols=false dropped the built-in idx trait definition")
	}
	if strings.Contains(output, "gosmithy.protocols#") {
		t.Errorf("-protocols=false still assembled the wire protocol definition")
	}
}

func TestValidateJSONASTInput(t *testing.T) {
	shared := filepath.Join("..", "..", "testdata", "loader", "valid", "__shared.json")
	fixture := filepath.Join("..", "..", "testdata", "loader", "valid", "service-with-rename.json")

	output, err := captureStdout(t, func() error {
		return run([]string{"validate", shared, fixture})
	})
	if err != nil {
		t.Fatalf("validate JSON AST: %v", err)
	}
	if output != "" {
		t.Errorf("valid JSON AST produced output: %q", output)
	}

	files, err := parseFiles([]string{fixture})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Version != idl.V1_0 {
		t.Fatalf("parsed JSON AST file = %#v", files)
	}
}

func TestParseJSONASTInput(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "loader", "valid", "main-test.json")
	output, err := captureStdout(t, func() error {
		return run([]string{"parse", path})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, `"kind": "service"`) || !strings.Contains(output, `"id": "example.weather#Weather"`) {
		t.Errorf("parse output missing service: %.300s", output)
	}
}

func TestValidateConstraintTraits(t *testing.T) {
	cases := []struct{ name, source string }{
		{"length_on_integer", `$version: "2.0"
namespace tdd

@length(min: 1)
integer Bad
`},
		{"length_min_greater_than_max", `$version: "2.0"
namespace tdd

@length(min: 5, max: 2)
string Bad
`},
		{"range_on_string", `$version: "2.0"
namespace tdd

@range(min: 1, max: 2)
string Bad
`},
		{"pattern_invalid_regex", `$version: "2.0"
namespace tdd

@pattern("[")
string Bad
`},
		{"unique_items_on_structure", `$version: "2.0"
namespace tdd

@uniqueItems
structure Bad {}
`},
		{"default_wrong_type", `$version: "2.0"
namespace tdd

structure Bad {
    count: Integer = "not a number"
}
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "model.smithy")
			if err := os.WriteFile(path, []byte(tc.source), 0o644); err != nil {
				t.Fatal(err)
			}
			output, err := captureStdout(t, func() error {
				return run([]string{"validate", path})
			})
			var exit *exitError
			if !errors.As(err, &exit) || exit.code != 1 {
				t.Fatalf("validate error = %v, want exit 1", err)
			}
			if !strings.Contains(output, "DANGER") {
				t.Errorf("output = %q, want a DANGER event", output)
			}
		})
	}
}
