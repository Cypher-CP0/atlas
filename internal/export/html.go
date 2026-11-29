package export

import (
	"bytes"
	_ "embed"
	"html/template"
	"io"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

//go:embed map.html
var mapTemplate string

var htmlMap = template.Must(template.New("map").Parse(mapTemplate))

type connection struct {
	ID       string
	Label    string
	Kind     string
	Outgoing bool
}

type asset struct {
	inventory.Node
	Links []connection
}

func writeHTML(w io.Writer, snapshot inventory.Snapshot) error {
	var diagram bytes.Buffer
	if err := writeSVG(&diagram, snapshot, true); err != nil {
		return err
	}

	nodes := make([]asset, len(snapshot.Nodes))
	positions := make(map[string]int, len(nodes))
	for i, node := range snapshot.Nodes {
		nodes[i].Node = node
		positions[node.ID] = i
	}
	for _, edge := range snapshot.Edges {
		from, to := &nodes[positions[edge.From]], &nodes[positions[edge.To]]
		from.Links = append(from.Links, connection{ID: to.ID, Label: to.Label, Kind: edge.Kind, Outgoing: true})
		to.Links = append(to.Links, connection{ID: from.ID, Label: from.Label, Kind: edge.Kind})
	}
	value := struct {
		Program       string
		Source        string
		Diagram       template.HTML
		Assets        []asset
		Relationships int
	}{
		Program: snapshot.Program,
		Source:  snapshot.Source,
		// writeSVG uses a fixed vocabulary and XML-escapes every imported field.
		Diagram:       template.HTML(diagram.String()),
		Assets:        nodes,
		Relationships: len(snapshot.Edges),
	}
	return htmlMap.Execute(w, value)
}
