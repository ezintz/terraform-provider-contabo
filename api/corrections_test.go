package api

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

// In the corrected description every correction has been made, as it would be in
// a newer description in which Contabo has made it itself. Each has to be
// refused there, or it would stay in the list unnoticed.
func TestACorrectionContaboHasMadeIsNoticed(t *testing.T) {
	corrected, err := Corrected()
	if err != nil {
		t.Fatal(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(corrected, &doc); err != nil {
		t.Fatal(err)
	}
	schemas := value(value(doc.Content[0], "components"), "schemas")
	for _, c := range corrections {
		schema := value(schemas, c.schema)
		if err := c.fix(schema, value(value(schema, "properties"), c.field), c.field); err == nil {
			t.Errorf("the correction of %s.%s is accepted although the description needs it no longer", c.schema, c.field)
		}
	}
}
