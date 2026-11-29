package export

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

type point struct{ x, y int }

var columns = [][]inventory.Kind{
	{inventory.Domain},
	{inventory.Subdomain},
	{inventory.IP},
	{inventory.Port},
	{inventory.HTTP},
	{inventory.Technology, inventory.Endpoint, inventory.Parameter, inventory.Finding},
}

func writeSVG(w io.Writer, snapshot inventory.Snapshot, linkAssets bool) error {
	const boxWidth, boxHeight = 196, 36
	const pitchX, pitchY = 234, 56
	positions := make(map[string]point, len(snapshot.Nodes))
	top := 92
	if linkAssets {
		top = 24
	}
	height, column := 160, 0
	for _, kinds := range columns {
		y := top
		for _, kind := range kinds {
			for _, node := range snapshot.Nodes {
				if node.Kind != kind {
					continue
				}
				positions[node.ID] = point{x: 28 + column*pitchX, y: y}
				y += pitchY
			}
		}
		if y > top {
			column++
			height = max(height, y+12)
		}
	}
	width := max(480, 56+column*pitchX)
	out := bufio.NewWriter(w)
	write := func() error {
		if _, err := fmt.Fprintf(out, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="system-ui, sans-serif">
<rect width="100%%" height="100%%" fill="#0c121d"/>
`, width, height, width, height); err != nil {
			return err
		}
		if !linkAssets {
			if _, err := fmt.Fprintf(out, `<text x="28" y="43" fill="#e8efff" font-size="21">Atlas · %s</text>
<text x="28" y="66" fill="#a3b5ce" font-size="13">%d assets · %d relationships</text>
`, xmlText(ellipsize(snapshot.Program, 28)), len(snapshot.Nodes), len(snapshot.Edges)); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(out, `<g fill="none" stroke="#527298" stroke-width="1.2">`+"\n"); err != nil {
			return err
		}
		for _, edge := range snapshot.Edges {
			from, to := positions[edge.From], positions[edge.To]
			if _, err := fmt.Fprintf(out, `<line x1="%d" y1="%d" x2="%d" y2="%d"><title>%s</title></line>`+"\n",
				from.x+boxWidth/2, from.y+boxHeight/2, to.x+boxWidth/2, to.y+boxHeight/2, xmlText(edge.Kind)); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(out, "</g>\n<g font-size=\"11\">\n"); err != nil {
			return err
		}
		for _, node := range snapshot.Nodes {
			p := positions[node.ID]
			if linkAssets {
				if _, err := fmt.Fprintf(out, `<a href="#asset-%s" aria-label="%s">`, xmlText(node.ID), xmlText(node.Label)); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintf(out, `<g><title>%s</title><rect x="%d" y="%d" width="%d" height="%d" rx="5" fill="#172438" stroke="#48688f"/>
<text x="%d" y="%d" fill="#9eb8d8">%s</text><text x="%d" y="%d" fill="#e8efff">%s</text></g>
`, xmlText(node.Label), p.x, p.y, boxWidth, boxHeight, p.x+8, p.y+13, xmlText(string(node.Kind)),
				p.x+8, p.y+28, xmlText(ellipsize(node.Label, 25))); err != nil {
				return err
			}
			if linkAssets {
				if _, err := io.WriteString(out, "</a>\n"); err != nil {
					return err
				}
			}
		}
		_, err := io.WriteString(out, "</g>\n</svg>\n")
		return err
	}
	if err := write(); err != nil {
		return err
	}
	return out.Flush()
}

func xmlText(value string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(value))
	return out.String()
}

func ellipsize(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit-1]) + "…"
}
