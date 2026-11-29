package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	Version      = 1
	MaxFileBytes = 16 << 20
	maxNodes     = 20000
	maxEdges     = 80000
)

type Kind string

const (
	Domain     Kind = "domain"
	Subdomain  Kind = "subdomain"
	IP         Kind = "ip"
	Port       Kind = "port"
	HTTP       Kind = "http"
	Technology Kind = "technology"
	Endpoint   Kind = "endpoint"
	Parameter  Kind = "parameter"
	Finding    Kind = "finding"
)

type Node struct {
	ID         string            `json:"id"`
	Kind       Kind              `json:"kind"`
	Label      string            `json:"label"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// Snapshot is a complete, owner-supplied inventory for one program.
type Snapshot struct {
	Version int    `json:"version"`
	Program string `json:"program"`
	Source  string `json:"source"`
	Nodes   []Node `json:"nodes"`
	Edges   []Edge `json:"edges"`
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

func ValidID(id string) bool {
	return identifier.MatchString(id)
}

func Decode(r io.Reader) (Snapshot, error) {
	var s Snapshot
	data, err := io.ReadAll(io.LimitReader(r, MaxFileBytes+1))
	if err != nil {
		return s, err
	}
	if len(data) > MaxFileBytes {
		return s, errors.New("inventory exceeds 16 MiB")
	}
	if !utf8.Valid(data) {
		return s, errors.New("inventory must be UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf("decode inventory: %w", err)
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return s, errors.New("expected exactly one JSON inventory")
	}
	// An empty inventory must be explicit because it marks all prior assets as removed.
	if err := s.Validate(); err != nil {
		return s, err
	}
	return s, nil
}

func (s Snapshot) Validate() error {
	if s.Version != Version {
		return fmt.Errorf("inventory version must be %d", Version)
	}
	if !ValidID(s.Program) {
		return errors.New("program must be a valid identifier")
	}
	if !validText(s.Source, 128) {
		return errors.New("source must be nonempty text of up to 128 bytes")
	}
	if s.Nodes == nil || s.Edges == nil {
		return errors.New("nodes and edges must be arrays")
	}
	if len(s.Nodes) > maxNodes || len(s.Edges) > maxEdges {
		return fmt.Errorf("inventory exceeds %d nodes or %d edges", maxNodes, maxEdges)
	}
	nodes := make(map[string]Kind, len(s.Nodes))
	for _, node := range s.Nodes {
		if !ValidID(node.ID) || !validText(node.Label, 2048) {
			return fmt.Errorf("invalid identifier or label for node %q", node.ID)
		}
		if _, exists := nodes[node.ID]; exists {
			return fmt.Errorf("duplicate node %q", node.ID)
		}
		if err := validateNode(node); err != nil {
			return err
		}
		nodes[node.ID] = node.Kind
	}
	edges := make(map[Edge]struct{}, len(s.Edges))
	for _, edge := range s.Edges {
		if !validRelationship(edge.Kind, nodes[edge.From], nodes[edge.To]) || edge.From == edge.To {
			return fmt.Errorf("invalid %q relationship from %q to %q", edge.Kind, edge.From, edge.To)
		}
		if _, exists := edges[edge]; exists {
			return fmt.Errorf("duplicate %q relationship from %q to %q", edge.Kind, edge.From, edge.To)
		}
		edges[edge] = struct{}{}
	}
	return nil
}

func (s Snapshot) Sorted() Snapshot {
	s.Nodes = slices.Clone(s.Nodes)
	s.Edges = slices.Clone(s.Edges)
	slices.SortFunc(s.Nodes, func(a, b Node) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(s.Edges, CompareEdges)
	return s
}

func CompareEdges(a, b Edge) int {
	if byFrom := strings.Compare(a.From, b.From); byFrom != 0 {
		return byFrom
	}
	if byTo := strings.Compare(a.To, b.To); byTo != 0 {
		return byTo
	}
	return strings.Compare(a.Kind, b.Kind)
}

func validateNode(node Node) error {
	switch node.Kind {
	case Domain, Subdomain, IP, Port, HTTP, Technology, Endpoint, Parameter, Finding:
	default:
		return fmt.Errorf("unknown node kind %q for %q", node.Kind, node.ID)
	}
	if len(node.Attributes) > 32 {
		return fmt.Errorf("too many attributes for node %q", node.ID)
	}
	for key, value := range node.Attributes {
		if !ValidID(key) || (value != "" && !validText(value, 4096)) {
			return fmt.Errorf("invalid attribute %q for node %q", key, node.ID)
		}
	}
	return nil
}

func validText(value string, maxBytes int) bool {
	return len(value) <= maxBytes && strings.TrimSpace(value) != "" && utf8.ValidString(value) &&
		!strings.ContainsFunc(value, func(r rune) bool {
			return unicode.IsControl(r) || r == 0xfffe || r == 0xffff
		})
}

func validRelationship(kind string, from, to Kind) bool {
	switch kind {
	case "contains":
		return from == Domain && to == Subdomain
	case "resolves_to":
		return (from == Domain || from == Subdomain) && to == IP
	case "hosts":
		return from == IP && to == Port
	case "runs":
		return from == Port && to == HTTP
	case "detail":
		return (from == HTTP && (to == Technology || to == Endpoint || to == Parameter || to == Finding)) ||
			(from == Endpoint && to == Parameter)
	default:
		return false
	}
}
