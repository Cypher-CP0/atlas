package inventory

import (
	"strings"
	"testing"
)

func TestDecodeRequiresExplicitCompleteSnapshot(t *testing.T) {
	for _, input := range []string{
		`{"version":1,"program":"p","source":"owner","edges":[]}`,
		`{"version":1,"program":"p","source":"owner","nodes":[],"edges":null}`,
		`{"version":1,"program":"p","source":"owner","nodes":[],"edges":[]} {}`,
		`{"version":1,"program":"p","source":"owner","nodes":[],"edges":[],"extra":1}`,
		`{"version":1,"program":"p","source":"owner","nodes":[{"id":"a","kind":"domain","label":"x"},{"id":"a","kind":"domain","label":"y"}],"edges":[]}`,
	} {
		if _, err := Decode(strings.NewReader(input)); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
	const empty = `{"version":1,"program":"p","source":"owner","nodes":[],"edges":[]}`
	if _, err := Decode(strings.NewReader(empty)); err != nil {
		t.Fatalf("explicit empty snapshot: %v", err)
	}
}
