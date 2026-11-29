package export

import (
	"bufio"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

func MediaType(format string) string {
	switch format {
	case "json":
		return "application/json"
	case "mermaid":
		return "text/plain; charset=utf-8"
	case "graphml":
		return "application/graphml+xml"
	case "svg":
		return "image/svg+xml"
	case "html":
		return "text/html; charset=utf-8"
	default:
		return ""
	}
}

func Write(w io.Writer, snapshot inventory.Snapshot, format string) error {
	switch format {
	case "json":
		encoder := json.NewEncoder(w)
		encoder.SetEscapeHTML(false)
		return encoder.Encode(snapshot)
	case "mermaid":
		return writeMermaid(w, snapshot)
	case "graphml":
		return writeGraphML(w, snapshot)
	case "svg":
		return writeSVG(w, snapshot, false)
	case "html":
		return writeHTML(w, snapshot)
	default:
		return fmt.Errorf("unknown export format %q", format)
	}
}

func writeMermaid(w io.Writer, snapshot inventory.Snapshot) error {
	out := bufio.NewWriter(w)
	nodeKeys := make(map[string]int, len(snapshot.Nodes))
	if _, err := fmt.Fprintln(out, "flowchart LR"); err != nil {
		return err
	}
	for key, node := range snapshot.Nodes {
		nodeKeys[node.ID] = key
		if _, err := fmt.Fprintf(out, "  n%d[\"%s\"]\n", key, mermaidLabel(node.Label)); err != nil {
			return err
		}
	}
	for _, edge := range snapshot.Edges {
		if _, err := fmt.Fprintf(out, "  n%d -->|%s| n%d\n", nodeKeys[edge.From], edge.Kind, nodeKeys[edge.To]); err != nil {
			return err
		}
	}
	return out.Flush()
}

func mermaidLabel(label string) string {
	var out strings.Builder
	for _, r := range label {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == ' ' {
			out.WriteRune(r)
			continue
		}
		out.WriteByte('#')
		out.WriteString(strconv.Itoa(int(r)))
		out.WriteByte(';')
	}
	return out.String()
}

type graphML struct {
	XMLName xml.Name   `xml:"graphml"`
	XMLNS   string     `xml:"xmlns,attr"`
	Keys    []graphKey `xml:"key"`
	Graph   graph      `xml:"graph"`
}

type graphKey struct {
	ID   string `xml:"id,attr"`
	For  string `xml:"for,attr"`
	Name string `xml:"attr.name,attr"`
	Type string `xml:"attr.type,attr"`
}

type graph struct {
	Default string      `xml:"edgedefault,attr"`
	Nodes   []graphNode `xml:"node"`
	Edges   []graphEdge `xml:"edge"`
}

type graphNode struct {
	ID   string      `xml:"id,attr"`
	Data []graphData `xml:"data"`
}

type graphEdge struct {
	Source string    `xml:"source,attr"`
	Target string    `xml:"target,attr"`
	Data   graphData `xml:"data"`
}

type graphData struct {
	Key   string `xml:"key,attr"`
	Value string `xml:",chardata"`
}

func writeGraphML(w io.Writer, snapshot inventory.Snapshot) error {
	doc := graphML{
		XMLNS: "http://graphml.graphdrawing.org/xmlns",
		Keys: []graphKey{
			{ID: "asset_id", For: "node", Name: "asset_id", Type: "string"},
			{ID: "label", For: "node", Name: "label", Type: "string"},
			{ID: "node_kind", For: "node", Name: "kind", Type: "string"},
			{ID: "attributes", For: "node", Name: "attributes", Type: "string"},
			{ID: "edge_kind", For: "edge", Name: "kind", Type: "string"},
		},
		Graph: graph{Default: "directed"},
	}
	ids := make(map[string]string, len(snapshot.Nodes))
	for index, node := range snapshot.Nodes {
		id := "n" + strconv.Itoa(index)
		ids[node.ID] = id
		attrs, err := json.Marshal(node.Attributes)
		if err != nil {
			return err
		}
		doc.Graph.Nodes = append(doc.Graph.Nodes, graphNode{
			ID: id,
			Data: []graphData{
				{Key: "asset_id", Value: node.ID},
				{Key: "label", Value: node.Label},
				{Key: "node_kind", Value: string(node.Kind)},
				{Key: "attributes", Value: string(attrs)},
			},
		})
	}
	for _, edge := range snapshot.Edges {
		doc.Graph.Edges = append(doc.Graph.Edges, graphEdge{
			Source: ids[edge.From],
			Target: ids[edge.To],
			Data:   graphData{Key: "edge_kind", Value: edge.Kind},
		})
	}
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	encoder := xml.NewEncoder(w)
	encoder.Indent("", "  ")
	return encoder.Encode(doc)
}
