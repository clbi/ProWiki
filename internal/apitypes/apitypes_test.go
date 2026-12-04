package apitypes

import (
	"flag"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite web/src/lib/api.gen.ts")

const (
	specPath = "../server/openapi.yaml"
	outPath  = "../../web/src/lib/api.gen.ts"
)

// TestGeneratedFileUpToDate fails when openapi.yaml changed without
// regenerating the frontend types. Run with -update to regenerate.
func TestGeneratedFileUpToDate(t *testing.T) {
	spec, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Generate(spec)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(outPath, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("web/src/lib/api.gen.ts is out of date; run: npm run gen:types (in web/)")
	}
}

func TestGenerate(t *testing.T) {
	spec := `
components:
  schemas:
    Thing:
      description: A thing.
      type: object
      required: [id]
      properties:
        id: { type: string }
        tags: { type: array, items: { type: string }, x-optional: true }
        kind: { type: string, enum: [a, b], nullable: true }
        parent: { type: [string, "null"] }
        extra: { type: object, additionalProperties: true }
        ref: { $ref: "#/components/schemas/Other" }
    Other:
      allOf:
        - $ref: "#/components/schemas/ThingInput"
        - type: object
          properties:
            n: { type: integer }
    ThingInput:
      type: object
      properties:
        "x-y": { type: boolean }
`
	got, err := Generate([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"export type Other = ThingInput & {\n  n: number\n}",
		"/** A thing. */\nexport type Thing = {\n  id: string\n  tags?: string[]\n  kind: 'a' | 'b' | null\n  parent: string | null\n  extra: Record<string, unknown>\n  ref: Other\n}",
		"export type ThingInput = {\n  'x-y'?: boolean\n}",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing\n%s\nin\n%s", want, got)
		}
	}
}
