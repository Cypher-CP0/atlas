package export

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

func TestHTMLExportLinksToEscapedAssetDetails(t *testing.T) {
	snapshot := inventory.Sample()
	for i := range snapshot.Nodes {
		if snapshot.Nodes[i].ID == "portal-service" {
			snapshot.Nodes[i].Label = `Portal "R&D" <Review>`
			snapshot.Nodes[i].Attributes["owner"] = "Research <Team>"
		}
	}
	var out bytes.Buffer
	if err := Write(&out, snapshot, "html"); err != nil {
		t.Fatal(err)
	}
	document := out.String()
	for _, content := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg"`,
		`href="#asset-portal-service"`,
		`id="asset-portal-service"`,
		`Research &lt;Team&gt;`,
		`default-src 'none'`,
	} {
		if !strings.Contains(document, content) {
			t.Errorf("missing %q", content)
		}
	}
	if strings.Contains(document, "<Review>") {
		t.Fatal("asset label leaked into export markup")
	}
}
