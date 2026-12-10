package jmespath

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type complianceCase struct {
	Expression string `json:"expression"`
	Error      string `json:"error"`
}

type complianceGroup struct {
	Comment string           `json:"comment"`
	Cases   []complianceCase `json:"cases"`
}

// TestComplianceParser uses the shared Smithy JMESPath compliance suite as the
// oracle for the vendored parser. Cases with a syntax error must fail to parse;
// everything else must parse (evaluation is out of scope here).
func TestComplianceParser(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "compliance", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no compliance files found")
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var groups []complianceGroup
			if err := json.Unmarshal(data, &groups); err != nil {
				t.Fatalf("parsing %s: %v", path, err)
			}
			for _, group := range groups {
				for _, tc := range group.Cases {
					_, err := NewParser().Parse(tc.Expression)
					if tc.Error == "syntax" {
						if err == nil {
							t.Errorf("%s: %q parsed, want a syntax error", group.Comment, tc.Expression)
						}
						continue
					}
					if err != nil {
						t.Errorf("%s: %q failed to parse: %v", group.Comment, tc.Expression, err)
					}
				}
			}
		})
	}
}

func TestStandardRejectsCommunitySyntax(t *testing.T) {
	for _, expression := range []string{
		"a + b",
		"a - b",
		"-a",
		"$",
		"$.a",
		"let $x = 1 in $x",
		"$x",
		"has(a, b)",
		"unknown_function(a)",
	} {
		if _, err := ParseStandard(expression); err == nil {
			t.Errorf("ParseStandard(%q) accepted community syntax", expression)
		}
	}
}

func TestStandardAcceptsStandardSyntax(t *testing.T) {
	for _, expression := range []string{
		"a",
		"a.b.c",
		"length(@) > `1`",
		"contains(@, 'a')",
		"!contains(@, 'id') && !contains(@, 'name')",
		"a[?b == 'c']",
		"sort_by(@, &a)",
		"length(string) < length(string2)",
	} {
		if _, err := ParseStandard(expression); err != nil {
			t.Errorf("ParseStandard(%q) failed: %v", expression, err)
		}
	}
}

func TestKindName(t *testing.T) {
	ast, err := ParseStandard("a.b")
	if err != nil {
		t.Fatal(err)
	}
	if got := ast.KindName(); !strings.Contains(got, "Subexpression") {
		t.Errorf("KindName() = %q, want a Subexpression", got)
	}
}
