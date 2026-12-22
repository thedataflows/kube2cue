package convert

import (
	"testing"

	"cuelang.org/go/cue/cuecontext"
)

func TestVerifyNumericValues(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		exported string
		equal    bool
	}{
		{name: "small exponent", input: "1e-7", exported: "1E-7", equal: true},
		{name: "smaller exponent", input: "1e-12", exported: "1E-12", equal: true},
		{name: "positive exponent", input: "1e+21", exported: "1e21", equal: true},
		{name: "signed zero", input: "-0.0", exported: "0", equal: true},
		{name: "large integer", input: "9007199254740993", exported: "9007199254740993", equal: true},
		{name: "different values", input: "1e-7", exported: "1e-8"},
		{name: "adjacent large integers", input: "9007199254740993", exported: "9007199254740994"},
		{name: "quoted number", input: "1e-7", exported: `"1e-7"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			object := []byte(`{"spec":{"threshold":` + tt.input + `}}`)
			source := `resources: [{spec: {threshold: ` + tt.exported + `}}]`
			v := cuecontext.New().CompileString(source)
			if err := v.Err(); err != nil {
				t.Fatal(err)
			}
			err := verify(v, model{objects: [][]byte{object}})
			if tt.equal && err != nil {
				t.Fatalf("equal numeric values rejected: %v", err)
			}
			if !tt.equal && err == nil {
				t.Fatal("different values accepted")
			}
		})
	}
}
