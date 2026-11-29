package diff

import (
	"context"
	"maps"

	"github.com/Cypher-CP0/atlas/internal/inventory"
	"github.com/Cypher-CP0/atlas/internal/store"
)

type NodeChange struct {
	Before inventory.Node `json:"before"`
	After  inventory.Node `json:"after"`
}

type Changes struct {
	AddedNodes   []inventory.Node `json:"added_nodes"`
	RemovedNodes []inventory.Node `json:"removed_nodes"`
	ChangedNodes []NodeChange     `json:"changed_nodes"`
	AddedEdges   []inventory.Edge `json:"added_edges"`
	RemovedEdges []inventory.Edge `json:"removed_edges"`
}

type Report struct {
	Before  *store.Run `json:"before"`
	After   store.Run  `json:"after"`
	Changes Changes    `json:"changes"`
}

func Compare(before, after inventory.Snapshot) Changes {
	before, after = before.Sorted(), after.Sorted()
	changes := Changes{
		AddedNodes:   []inventory.Node{},
		RemovedNodes: []inventory.Node{},
		ChangedNodes: []NodeChange{},
		AddedEdges:   []inventory.Edge{},
		RemovedEdges: []inventory.Edge{},
	}
	oldNodes, newNodes := indexNodes(before.Nodes), indexNodes(after.Nodes)
	for _, node := range after.Nodes {
		old, exists := oldNodes[node.ID]
		if !exists {
			changes.AddedNodes = append(changes.AddedNodes, node)
		} else if old.Kind != node.Kind || old.Label != node.Label || !maps.Equal(old.Attributes, node.Attributes) {
			changes.ChangedNodes = append(changes.ChangedNodes, NodeChange{Before: old, After: node})
		}
	}
	for _, node := range before.Nodes {
		if _, exists := newNodes[node.ID]; !exists {
			changes.RemovedNodes = append(changes.RemovedNodes, node)
		}
	}
	oldEdges, newEdges := indexEdges(before.Edges), indexEdges(after.Edges)
	for _, edge := range after.Edges {
		if _, exists := oldEdges[edge]; !exists {
			changes.AddedEdges = append(changes.AddedEdges, edge)
		}
	}
	for _, edge := range before.Edges {
		if _, exists := newEdges[edge]; !exists {
			changes.RemovedEdges = append(changes.RemovedEdges, edge)
		}
	}
	return changes
}

func Load(ctx context.Context, db *store.Store, program string, id int64) (Report, error) {
	after, current, err := db.Load(ctx, program, id)
	if err != nil {
		return Report{}, err
	}
	previous, err := db.Runs(ctx, program, after.ID, 1)
	if err != nil {
		return Report{}, err
	}
	var old inventory.Snapshot
	report := Report{After: after}
	if len(previous) == 1 {
		run, snapshot, err := db.Load(ctx, program, previous[0].ID)
		if err != nil {
			return Report{}, err
		}
		old, report.Before = snapshot, &run
	}
	report.Changes = Compare(old, current)
	return report, nil
}

func indexNodes(nodes []inventory.Node) map[string]inventory.Node {
	index := make(map[string]inventory.Node, len(nodes))
	for _, node := range nodes {
		index[node.ID] = node
	}
	return index
}

func indexEdges(edges []inventory.Edge) map[inventory.Edge]struct{} {
	index := make(map[inventory.Edge]struct{}, len(edges))
	for _, edge := range edges {
		index[edge] = struct{}{}
	}
	return index
}
