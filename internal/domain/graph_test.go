package domain_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pj-hoakari/tolo-graph-authoring/internal/domain"
)

func ptr[T any](v T) *T { return &v }

func venue() domain.GraphDocument {
	return domain.GraphDocument{
		Nodes: []domain.Node{
			{ID: "stage", Type: domain.NodeTypeGoal, Labels: map[string]string{"ja": "舞台", "en": "Stage"}, GroupID: "hall", Layout: domain.Layout{X: 40, Y: 20}},
			{ID: "south", Type: domain.NodeTypeExternal, Labels: map[string]string{"ja": "南口"}, Layout: domain.Layout{X: 0, Y: 300}},
			{ID: "gate", Type: domain.NodeTypeTransitOnly, Labels: nil, GroupID: "floor", Layout: domain.Layout{X: 10, Y: 200, Width: ptr(12.0)}},
			{ID: "north", Type: domain.NodeTypeExternal, Layout: domain.Layout{X: 0, Y: -300}},
			{ID: "lobby", Type: domain.NodeTypeGoalTransitMixed, Labels: map[string]string{}, Layout: domain.Layout{X: 5, Y: 5}},
		},
		Groups: []domain.Group{
			{ID: "hall", Labels: map[string]string{"ja": "ホール"}, ParentGroupID: "floor", Layout: domain.Layout{X: 30, Y: 10, Width: ptr(100.0), Height: ptr(80.0)}},
			{ID: "floor", MinWidth: ptr(300.0), MinHeight: ptr(250.0), Layout: domain.Layout{X: 0, Y: 0, Width: ptr(320.0), Height: ptr(260.0)}},
		},
		Edges: []domain.Edge{
			{ID: "walk", SourceNodeID: "gate", TargetNodeID: "stage", Direction: domain.EdgeDirectionBothWays, Label: ptr("通路")},
			{ID: "entry", SourceNodeID: "south", TargetNodeID: "gate", Direction: domain.EdgeDirectionOneWay, Label: ptr("入場")},
			{ID: "exit", SourceNodeID: "lobby", TargetNodeID: "north", Direction: domain.EdgeDirectionOneWay},
			{ID: "aisle", SourceNodeID: "lobby", TargetNodeID: "stage", Direction: domain.EdgeDirectionOneWay, Label: ptr("")},
		},
	}
}

func newGraph(t *testing.T, document domain.GraphDocument) domain.Graph {
	t.Helper()

	graph, err := domain.NewGraph("a1b2c3d4e5f60718", "fedcba9876543210", document)
	if err != nil {
		t.Fatalf("NewGraph() error = %v", err)
	}

	return graph
}

func TestDraftIsTheDocumentInCanonicalOrderAndSurvivesItsParts(t *testing.T) {
	t.Parallel()

	want := venue()
	slices.SortFunc(want.Nodes, func(a, b domain.Node) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(want.Groups, func(a, b domain.Group) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(want.Edges, func(a, b domain.Edge) int { return strings.Compare(a.ID, b.ID) })

	graph := newGraph(t, venue())
	if got := graph.Draft(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Draft() = %+v, want %+v", got, want)
	}

	restored, err := domain.RestoreGraph(graph.TenantPublicID(), graph.EventPublicID(), graph.DraftParts(), domain.Placements{}, "")
	if err != nil {
		t.Fatalf("RestoreGraph() error = %v", err)
	}

	if got := restored.Draft(); !reflect.DeepEqual(got, want) {
		t.Errorf("Draft() restored from parts = %+v, want %+v", got, want)
	}

	if restored.DraftRevisionID() != graph.DraftRevisionID() {
		t.Errorf("DraftRevisionID() restored from parts = %q, want %q", restored.DraftRevisionID(), graph.DraftRevisionID())
	}
}

func TestKernelExcludesExternalNodesAndMarksTheirNeighboursAsBoundary(t *testing.T) {
	t.Parallel()

	got := venue().Parts().Kernel
	want := domain.GraphKernel{
		Points: []domain.Point{
			{ID: "gate", Type: domain.PointTypeTransitOnly, Boundary: &domain.PointBoundary{Direction: domain.BoundaryDirectionEntry, Active: true}},
			{ID: "lobby", Type: domain.PointTypeGoalTransitMixed, Boundary: &domain.PointBoundary{Direction: domain.BoundaryDirectionExit, Active: true}},
			{ID: "stage", Type: domain.PointTypeGoal, Boundary: nil},
		},
		Routes: []domain.Route{
			{ID: "aisle", FromPointID: "lobby", ToPointID: "stage", Direction: domain.DirectionAttributeOneWay},
			{ID: "walk", FromPointID: "gate", ToPointID: "stage", Direction: domain.DirectionAttributeBothWays},
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parts().Kernel = %+v, want %+v", got, want)
	}
}

func TestRevisionIDOfAGraphWithoutDirectionChangeableRoutesIsUnchanged(t *testing.T) {
	t.Parallel()

	if got, want := newGraph(t, venue()).DraftRevisionID(), "661eb61c5771a755"; got != want {
		t.Errorf("DraftRevisionID() = %q, want %q", got, want)
	}
}

func TestDirectionChangeableRouteAndItsCapacityHintSurviveTheDraftAndReachTheKernel(t *testing.T) {
	t.Parallel()

	document := venue()
	document.Edges[0].DirectionChangeable, document.Edges[0].CapacityHint = true, ptr(45.5)
	document.Nodes = append(document.Nodes, domain.Node{ID: "foyer", Type: domain.NodeTypeTransitOnly})
	document.Edges = append(document.Edges, domain.Edge{ID: "side", SourceNodeID: "foyer", TargetNodeID: "lobby", Direction: domain.EdgeDirectionBothWays, DirectionChangeable: true})

	graph := newGraph(t, document)

	restored, err := domain.RestoreGraph(graph.TenantPublicID(), graph.EventPublicID(), graph.DraftParts(), domain.Placements{}, "")
	if err != nil {
		t.Fatalf("RestoreGraph() error = %v", err)
	}

	edges := make(map[string]domain.Edge)
	for _, edge := range restored.Draft().Edges {
		edges[edge.ID] = edge
	}

	if got := edges["walk"]; !got.DirectionChangeable || got.CapacityHint == nil || *got.CapacityHint != 45.5 {
		t.Errorf("restored edge walk = %+v, want direction changeable with capacity hint 45.5", got)
	}

	if got := edges["side"]; !got.DirectionChangeable || got.CapacityHint != nil {
		t.Errorf("restored edge side = %+v, want direction changeable without capacity hint", got)
	}

	if got := edges["aisle"]; got.DirectionChangeable || got.CapacityHint != nil {
		t.Errorf("restored edge aisle = %+v, want neither direction changeable nor capacity hint", got)
	}

	routes := make(map[string]domain.Route)
	for _, route := range restored.DraftParts().Kernel.Routes {
		routes[route.ID] = route
	}

	if got := routes["walk"]; !got.DirectionChangeable || got.CapacityHint == nil || *got.CapacityHint != 45.5 {
		t.Errorf("kernel route walk = %+v, want direction changeable with capacity hint 45.5", got)
	}

	if graph.DraftRevisionID() == newGraph(t, venue()).DraftRevisionID() {
		t.Errorf("DraftRevisionID() = %q, want it to differ from the graph without direction changeable routes", graph.DraftRevisionID())
	}
}

func TestBoundaryDirectionFollowsEdgesToExternals(t *testing.T) {
	t.Parallel()

	oneWay, bothWays := domain.EdgeDirectionOneWay, domain.EdgeDirectionBothWays
	edge := func(id, source, target string, direction domain.EdgeDirection) domain.Edge {
		return domain.Edge{ID: id, SourceNodeID: source, TargetNodeID: target, Direction: direction}
	}

	boundary := func(direction domain.BoundaryDirection) *domain.PointBoundary {
		return &domain.PointBoundary{Direction: direction, Active: true}
	}

	for _, tc := range []struct {
		name      string
		nodeType  domain.NodeType
		edges     []domain.Edge
		pointType domain.PointType
		want      *domain.PointBoundary
	}{
		{"not connected", domain.NodeTypeGoal, nil, domain.PointTypeGoal, nil},
		{"one way from an external", domain.NodeTypeGoal, []domain.Edge{edge("e", "x", "p", oneWay)}, domain.PointTypeGoal, boundary(domain.BoundaryDirectionEntry)},
		{"one way to an external", domain.NodeTypeGoalTransitMixed, []domain.Edge{edge("e", "p", "y", oneWay)}, domain.PointTypeGoalTransitMixed, boundary(domain.BoundaryDirectionExit)},
		{"both ways from an external", domain.NodeTypeTransitOnly, []domain.Edge{edge("e", "x", "p", bothWays)}, domain.PointTypeTransitOnly, boundary(domain.BoundaryDirectionEntryAndExit)},
		{"both ways to an external", domain.NodeTypeTransitOnly, []domain.Edge{edge("e", "p", "y", bothWays)}, domain.PointTypeTransitOnly, boundary(domain.BoundaryDirectionEntryAndExit)},
		{"entry and exit through two externals", domain.NodeTypeGoal, []domain.Edge{edge("in", "x", "p", oneWay), edge("out", "p", "y", oneWay)}, domain.PointTypeGoal, boundary(domain.BoundaryDirectionEntryAndExit)},
		{"two entries", domain.NodeTypeGoal, []domain.Edge{edge("a", "x", "p", oneWay), edge("b", "y", "p", oneWay)}, domain.PointTypeGoal, boundary(domain.BoundaryDirectionEntry)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := domain.GraphDocument{
				Nodes: []domain.Node{{ID: "p", Type: tc.nodeType}, {ID: "x", Type: domain.NodeTypeExternal}, {ID: "y", Type: domain.NodeTypeExternal}},
				Edges: tc.edges,
			}.Parts().Kernel.Points
			want := []domain.Point{{ID: "p", Type: tc.pointType, Boundary: tc.want}}

			if !reflect.DeepEqual(got, want) {
				t.Errorf("Parts().Kernel.Points = %+v, want %+v", got, want)
			}
		})
	}
}

func TestWithDraftRejectsStructurallyInvalidDocuments(t *testing.T) {
	t.Parallel()

	goal := func(id string) domain.Node { return domain.Node{ID: id, Type: domain.NodeTypeGoal} }
	external := func(id string) domain.Node { return domain.Node{ID: id, Type: domain.NodeTypeExternal} }
	edge := func(id, source, target string) domain.Edge {
		return domain.Edge{ID: id, SourceNodeID: source, TargetNodeID: target, Direction: domain.EdgeDirectionOneWay}
	}
	bothWays := func(edge domain.Edge) domain.Edge {
		edge.Direction = domain.EdgeDirectionBothWays

		return edge
	}
	changeable := func(edge domain.Edge, capacity *float64) domain.Edge {
		edge.DirectionChangeable, edge.CapacityHint = true, capacity

		return edge
	}

	type violation struct {
		Kind        domain.ViolationKind
		ElementKind domain.ElementKind
		ElementID   string
		RelatedIDs  []string
	}

	node, group, edgeKind, gate := domain.ElementKindNode, domain.ElementKindGroup, domain.ElementKindEdge, domain.ElementKindGate
	gates := func(ids ...string) []domain.GateDesignation {
		designations := make([]domain.GateDesignation, 0, len(ids))
		for _, id := range ids {
			designations = append(designations, domain.GateDesignation{NodeID: id})
		}

		return designations
	}

	for _, tc := range []struct {
		name     string
		document domain.GraphDocument
		want     []violation
	}{
		{"collects violations of nodes, groups and edges", domain.GraphDocument{Nodes: []domain.Node{goal("a"), external("x")}, Groups: []domain.Group{{ID: "g"}}, Edges: []domain.Edge{edge("loop", "a", "a")}}, []violation{{domain.ViolationKindSelfLoopEdge, edgeKind, "loop", []string{"a"}}, {domain.ViolationKindExternalNodeWithoutEdge, node, "x", nil}, {domain.ViolationKindGroupWithoutMembers, group, "g", nil}}},
		{"duplicate node ID", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("a")}}, []violation{{domain.ViolationKindDuplicateNodeID, node, "a", nil}, {domain.ViolationKindNodeWithoutRoute, node, "a", nil}}},
		{"duplicate group ID", domain.GraphDocument{Groups: []domain.Group{{ID: "g"}, {ID: "g"}}}, []violation{{domain.ViolationKindDuplicateGroupID, group, "g", nil}, {domain.ViolationKindGroupWithoutMembers, group, "g", nil}}},
		{"duplicate edge ID", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{edge("e", "a", "b"), edge("e", "b", "a")}}, []violation{{domain.ViolationKindDuplicateEdgeID, edgeKind, "e", nil}}},
		{"unspecified node type", domain.GraphDocument{Nodes: []domain.Node{{ID: "a"}}}, []violation{{domain.ViolationKindNodeWithoutType, node, "a", nil}, {domain.ViolationKindNodeWithoutRoute, node, "a", nil}}},
		{"unspecified edge direction", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{{ID: "e", SourceNodeID: "a", TargetNodeID: "b"}}}, []violation{{domain.ViolationKindEdgeWithoutDirection, edgeKind, "e", nil}}},
		{"dangling edge source", domain.GraphDocument{Nodes: []domain.Node{goal("b")}, Edges: []domain.Edge{edge("e", "a", "b")}}, []violation{{domain.ViolationKindMissingNode, edgeKind, "e", []string{"a"}}, {domain.ViolationKindNodeWithoutRoute, node, "b", nil}}},
		{"dangling edge target", domain.GraphDocument{Nodes: []domain.Node{goal("a")}, Edges: []domain.Edge{edge("e", "a", "b")}}, []violation{{domain.ViolationKindMissingNode, edgeKind, "e", []string{"b"}}, {domain.ViolationKindNodeWithoutRoute, node, "a", nil}}},
		{"node in missing group", domain.GraphDocument{Nodes: []domain.Node{{ID: "a", Type: domain.NodeTypeGoal, GroupID: "g"}}}, []violation{{domain.ViolationKindMissingGroup, node, "a", []string{"g"}}, {domain.ViolationKindNodeWithoutRoute, node, "a", nil}}},
		{"missing parent group", domain.GraphDocument{Groups: []domain.Group{{ID: "g", ParentGroupID: "missing"}}}, []violation{{domain.ViolationKindMissingParentGroup, group, "g", []string{"missing"}}, {domain.ViolationKindGroupWithoutMembers, group, "g", nil}}},
		{"group is its own parent", domain.GraphDocument{Groups: []domain.Group{{ID: "g", ParentGroupID: "g"}}}, []violation{{domain.ViolationKindGroupCycle, group, "g", nil}}},
		{"group parent cycle", domain.GraphDocument{Groups: []domain.Group{{ID: "a", ParentGroupID: "b"}, {ID: "b", ParentGroupID: "c"}, {ID: "c", ParentGroupID: "a"}}}, []violation{{domain.ViolationKindGroupCycle, group, "a", nil}, {domain.ViolationKindGroupCycle, group, "b", nil}, {domain.ViolationKindGroupCycle, group, "c", nil}}},
		{"cycle above a valid group", domain.GraphDocument{Groups: []domain.Group{{ID: "leaf", ParentGroupID: "a"}, {ID: "a", ParentGroupID: "b"}, {ID: "b", ParentGroupID: "a"}}}, []violation{{domain.ViolationKindGroupCycle, group, "leaf", nil}, {domain.ViolationKindGroupCycle, group, "a", nil}, {domain.ViolationKindGroupCycle, group, "b", nil}, {domain.ViolationKindGroupWithoutMembers, group, "leaf", nil}}},
		{"external node in a group", domain.GraphDocument{Nodes: []domain.Node{{ID: "x", Type: domain.NodeTypeExternal, GroupID: "g"}}, Groups: []domain.Group{{ID: "g"}}}, []violation{{domain.ViolationKindExternalNodeInGroup, node, "x", []string{"g"}}, {domain.ViolationKindExternalNodeWithoutEdge, node, "x", nil}}},
		{"non-finite node layout", domain.GraphDocument{Nodes: []domain.Node{{ID: "a", Type: domain.NodeTypeGoal, Layout: domain.Layout{X: math.Inf(1)}}}}, []violation{{domain.ViolationKindNonFiniteNodeLayout, node, "a", nil}, {domain.ViolationKindNodeWithoutRoute, node, "a", nil}}},
		{"non-finite group minimum size", domain.GraphDocument{Groups: []domain.Group{{ID: "g", MinWidth: ptr(math.NaN())}}}, []violation{{domain.ViolationKindNonFiniteGroupLayout, group, "g", nil}, {domain.ViolationKindGroupWithoutMembers, group, "g", nil}}},
		{"edge between external nodes", domain.GraphDocument{Nodes: []domain.Node{external("x"), external("y")}, Edges: []domain.Edge{edge("e", "x", "y")}}, []violation{{domain.ViolationKindEdgeBetweenExternalNodes, edgeKind, "e", nil}}},
		{"empty node ID", domain.GraphDocument{Nodes: []domain.Node{goal(""), goal("b")}, Edges: []domain.Edge{edge("e", "", "b")}}, []violation{{domain.ViolationKindEmptyNodeID, node, "", nil}, {domain.ViolationKindMissingNode, edgeKind, "e", []string{""}}, {domain.ViolationKindNodeWithoutRoute, node, "b", nil}}},
		{"empty group ID", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Groups: []domain.Group{{ID: ""}}, Edges: []domain.Edge{edge("e", "a", "b")}}, []violation{{domain.ViolationKindEmptyGroupID, group, "", nil}}},
		{"empty edge ID", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{edge("", "a", "b")}}, []violation{{domain.ViolationKindEmptyEdgeID, edgeKind, "", nil}, {domain.ViolationKindNodeWithoutRoute, node, "a", nil}, {domain.ViolationKindNodeWithoutRoute, node, "b", nil}}},
		{"self-loop edge", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{edge("e", "a", "b"), edge("loop", "a", "a")}}, []violation{{domain.ViolationKindSelfLoopEdge, edgeKind, "loop", []string{"a"}}}},
		{"isolated point", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b"), goal("c")}, Edges: []domain.Edge{edge("e", "a", "b")}}, []violation{{domain.ViolationKindNodeWithoutRoute, node, "c", nil}}},
		{"point linked only to an external node", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b"), goal("c"), external("x")}, Edges: []domain.Edge{edge("e", "a", "b"), edge("in", "x", "c")}}, []violation{{domain.ViolationKindNodeWithoutRoute, node, "c", nil}}},
		{"unconnected external node", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b"), external("x")}, Edges: []domain.Edge{edge("e", "a", "b")}}, []violation{{domain.ViolationKindExternalNodeWithoutEdge, node, "x", nil}}},
		{"empty group", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Groups: []domain.Group{{ID: "g"}}, Edges: []domain.Edge{edge("e", "a", "b")}}, []violation{{domain.ViolationKindGroupWithoutMembers, group, "g", nil}}},
		{"gate on a missing node", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{edge("e", "a", "b")}, Gates: gates("a", "z", "")}, []violation{{domain.ViolationKindMissingGateNode, gate, "z", nil}, {domain.ViolationKindMissingGateNode, gate, "", nil}}},
		{"gate on an external node", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b"), external("x")}, Edges: []domain.Edge{edge("e", "a", "b"), edge("in", "x", "a")}, Gates: gates("x")}, []violation{{domain.ViolationKindExternalNodeAsGate, gate, "x", nil}}},
		{"node designated as a gate twice", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{edge("e", "a", "b")}, Gates: gates("a", "b", "a", "z", "z")}, []violation{{domain.ViolationKindDuplicateGate, gate, "a", nil}, {domain.ViolationKindMissingGateNode, gate, "z", nil}, {domain.ViolationKindDuplicateGate, gate, "z", nil}}},
		{"direction changeable one-way edge", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{changeable(edge("e", "a", "b"), nil)}}, []violation{{domain.ViolationKindDirectionChangeableWithoutBothWays, edgeKind, "e", nil}}},
		{"direction changeable edge without direction", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{{ID: "e", SourceNodeID: "a", TargetNodeID: "b", DirectionChangeable: true}}}, []violation{{domain.ViolationKindEdgeWithoutDirection, edgeKind, "e", nil}, {domain.ViolationKindDirectionChangeableWithoutBothWays, edgeKind, "e", nil}}},
		{"direction changeable edge to an external node", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b"), external("x")}, Edges: []domain.Edge{edge("e", "a", "b"), changeable(bothWays(edge("in", "x", "a")), nil)}}, []violation{{domain.ViolationKindDirectionChangeableExternalEdge, edgeKind, "in", nil}}},
		{"zero capacity hint", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{changeable(bothWays(edge("e", "a", "b")), ptr(0.0))}}, []violation{{domain.ViolationKindInvalidCapacityHint, edgeKind, "e", nil}}},
		{"negative capacity hint", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{changeable(bothWays(edge("e", "a", "b")), ptr(-1.0))}}, []violation{{domain.ViolationKindInvalidCapacityHint, edgeKind, "e", nil}}},
		{"non-finite capacity hint", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Edges: []domain.Edge{changeable(bothWays(edge("e", "a", "b")), ptr(math.Inf(1))), changeable(bothWays(edge("f", "b", "a")), ptr(math.NaN()))}}, []violation{{domain.ViolationKindInvalidCapacityHint, edgeKind, "e", nil}, {domain.ViolationKindInvalidCapacityHint, edgeKind, "f", nil}}},
		{"capacity hint on an edge to an external node", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b"), external("x")}, Edges: []domain.Edge{edge("e", "a", "b"), {ID: "in", SourceNodeID: "x", TargetNodeID: "a", Direction: domain.EdgeDirectionOneWay, CapacityHint: ptr(30.0)}}}, []violation{{domain.ViolationKindCapacityHintExternalEdge, edgeKind, "in", nil}}},
		{"group containing only an empty child group", domain.GraphDocument{Nodes: []domain.Node{goal("a"), goal("b")}, Groups: []domain.Group{{ID: "outer"}, {ID: "inner", ParentGroupID: "outer"}}, Edges: []domain.Edge{edge("e", "a", "b")}}, []violation{{domain.ViolationKindGroupWithoutMembers, group, "inner", nil}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.NewGraph("a1b2c3d4e5f60718", "fedcba9876543210", tc.document)
			if !errors.Is(err, domain.ErrInvalidGraphDocument) {
				t.Fatalf("NewGraph() error = %v, want %v", err, domain.ErrInvalidGraphDocument)
			}

			var violations domain.GraphViolations
			if !errors.As(err, &violations) {
				t.Fatalf("NewGraph() error = %v, want domain.GraphViolations", err)
			}

			got := make([]violation, 0, len(violations))
			for _, v := range violations {
				got = append(got, violation{v.Kind, v.ElementKind, v.ElementID, v.RelatedIDs})
			}

			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("NewGraph() violations = %v, want %v", got, tc.want)
			}
		})
	}

	nested := domain.GraphDocument{
		Nodes:  []domain.Node{{ID: "a", Type: domain.NodeTypeGoal, GroupID: "c"}, goal("b"), external("x"), external("y")},
		Groups: []domain.Group{{ID: "a"}, {ID: "b", ParentGroupID: "a"}, {ID: "c", ParentGroupID: "b"}},
		Edges:  []domain.Edge{edge("in", "x", "a"), edge("walk", "a", "b"), edge("out", "a", "y")},
	}
	if _, err := domain.NewGraph("a1b2c3d4e5f60718", "fedcba9876543210", nested); err != nil {
		t.Errorf("NewGraph() of deeply nested groups and several externals error = %v, want nil", err)
	}
}

func TestDraftRevisionIDIgnoresLayout(t *testing.T) {
	t.Parallel()

	base := newGraph(t, venue()).DraftRevisionID()

	for _, tc := range []struct {
		name string
		edit func(*domain.GraphDocument)
	}{
		{"node moved", func(d *domain.GraphDocument) { d.Nodes[0].Layout = domain.Layout{X: 999, Y: 999} }},
		{"node regrouped", func(d *domain.GraphDocument) { d.Nodes[4].GroupID = "hall" }},
		{"group resized", func(d *domain.GraphDocument) {
			d.Groups[1].Layout.Width = ptr(500.0)
			d.Groups[1].MinWidth = ptr(400.0)
		}},
		{"group unnested", func(d *domain.GraphDocument) { d.Groups[0].ParentGroupID = "" }},
		{"external moved and renamed", func(d *domain.GraphDocument) {
			d.Nodes[1].Layout = domain.Layout{X: 1, Y: 1}
			d.Nodes[1].Labels = map[string]string{"ja": "東口"}
		}},
		{"external edges swapped between externals", func(d *domain.GraphDocument) {
			d.Edges[1].SourceNodeID, d.Edges[2].TargetNodeID = "north", "south"
		}},
		{"external edge renamed", func(d *domain.GraphDocument) { d.Edges[2].Label = ptr("出口") }},
		{"elements reordered", func(d *domain.GraphDocument) {
			slices.Reverse(d.Nodes)
			slices.Reverse(d.Groups)
			slices.Reverse(d.Edges)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			document := venue()
			tc.edit(&document)

			if got := newGraph(t, document).DraftRevisionID(); got != base {
				t.Errorf("DraftRevisionID() = %q, want unchanged %q", got, base)
			}
		})
	}
}

func TestDraftRevisionIDFollowsKernelAndLabels(t *testing.T) {
	t.Parallel()

	base := newGraph(t, venue()).DraftRevisionID()

	for _, tc := range []struct {
		name string
		edit func(*domain.GraphDocument)
	}{
		{"external connection added", func(d *domain.GraphDocument) {
			d.Edges = append(d.Edges, domain.Edge{ID: "side", SourceNodeID: "north", TargetNodeID: "lobby", Direction: domain.EdgeDirectionOneWay})
		}},
		{"external connection removed", func(d *domain.GraphDocument) {
			d.Edges = slices.Delete(d.Edges, 1, 3)
			d.Nodes = slices.DeleteFunc(d.Nodes, func(n domain.Node) bool { return n.Type == domain.NodeTypeExternal })
		}},
		{"external edge made both ways", func(d *domain.GraphDocument) { d.Edges[1].Direction = domain.EdgeDirectionBothWays }},
		{"external edge reversed", func(d *domain.GraphDocument) {
			d.Edges[2].SourceNodeID, d.Edges[2].TargetNodeID = d.Edges[2].TargetNodeID, d.Edges[2].SourceNodeID
		}},
		{"point type changed", func(d *domain.GraphDocument) { d.Nodes[0].Type = domain.NodeTypeGoalTransitMixed }},
		{"point renamed", func(d *domain.GraphDocument) { d.Nodes[0].Labels = map[string]string{"ja": "大舞台"} }},
		{"group renamed", func(d *domain.GraphDocument) { d.Groups[0].Labels = map[string]string{"ja": "大ホール"} }},
		{"route renamed", func(d *domain.GraphDocument) { d.Edges[0].Label = ptr("廊下") }},
		{"gate designated", func(d *domain.GraphDocument) { d.Gates = []domain.GateDesignation{{NodeID: "gate"}} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			document := venue()
			tc.edit(&document)

			if got := newGraph(t, document).DraftRevisionID(); got == base {
				t.Errorf("DraftRevisionID() = %q, want a new revision", got)
			}
		})
	}
}

func TestPublishedRevisionServesItsKernel(t *testing.T) {
	t.Parallel()

	kernel := venue().Parts().Kernel
	got := domain.PublishedRevision{
		TenantPublicID: "a1b2c3d4e5f60718",
		EventPublicID:  "fedcba9876543210",
		RevisionID:     "0123456789abcdef",
		Kernel:         kernel,
	}.KernelGraph()
	want := domain.KernelGraph{EventPublicID: "fedcba9876543210", RevisionID: "0123456789abcdef", Points: kernel.Points, Routes: kernel.Routes}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("KernelGraph() = %+v, want %+v", got, want)
	}
}

func chain(points, routes, externals int) domain.GraphDocument {
	var document domain.GraphDocument

	for i := range points {
		document.Nodes = append(document.Nodes, domain.Node{ID: fmt.Sprintf("p%02d", i), Type: domain.NodeTypeGoal, Labels: map[string]string{"ja": fmt.Sprintf("地点%d", i)}})
	}

	for i := range routes {
		from := i % (points - 1)
		document.Edges = append(document.Edges, domain.Edge{
			ID: fmt.Sprintf("r%03d", i), SourceNodeID: fmt.Sprintf("p%02d", from), TargetNodeID: fmt.Sprintf("p%02d", from+1), Direction: domain.EdgeDirectionOneWay,
		})
	}

	for i := range externals {
		document.Nodes = append(document.Nodes, domain.Node{ID: fmt.Sprintf("x%02d", i), Type: domain.NodeTypeExternal})
		document.Edges = append(document.Edges, domain.Edge{
			ID: fmt.Sprintf("x%02d-in", i), SourceNodeID: fmt.Sprintf("x%02d", i), TargetNodeID: "p00", Direction: domain.EdgeDirectionOneWay,
		})
	}

	return document
}

func withLabels(document domain.GraphDocument, labels map[string]map[string]string) domain.GraphDocument {
	for i, node := range document.Nodes {
		if label, ok := labels[node.ID]; ok {
			document.Nodes[i].Labels = label
		}
	}

	return document
}

func TestVerifyPublishableRejectsDraftsThatCannotBePublished(t *testing.T) {
	t.Parallel()

	type violation struct {
		Kind        domain.ViolationKind
		ElementKind domain.ElementKind
		ElementID   string
	}

	unspecified, node := domain.ElementKindUnspecified, domain.ElementKindNode

	for _, tc := range []struct {
		name     string
		document domain.GraphDocument
		want     []violation
	}{
		{"graph without points", domain.GraphDocument{}, []violation{{domain.ViolationKindGraphWithoutPoint, unspecified, ""}}},
		{"points without labels", venue(), []violation{{domain.ViolationKindPointWithoutLabel, node, "gate"}, {domain.ViolationKindPointWithoutLabel, node, "lobby"}}},
		{"point whose labels are all empty strings", withLabels(chain(2, 1, 0), map[string]map[string]string{"p01": {"ja": "", "en": ""}}), []violation{{domain.ViolationKindPointWithoutLabel, node, "p01"}}},
		{"more than 20 points", chain(21, 20, 0), []violation{{domain.ViolationKindTooManyPoints, unspecified, ""}}},
		{"more than 100 routes", chain(2, 101, 0), []violation{{domain.ViolationKindTooManyRoutes, unspecified, ""}}},
		{
			"overlapping violations", withLabels(chain(21, 101, 0), map[string]map[string]string{"p03": {"ja": ""}, "p07": nil}),
			[]violation{{domain.ViolationKindPointWithoutLabel, node, "p03"}, {domain.ViolationKindPointWithoutLabel, node, "p07"}, {domain.ViolationKindTooManyPoints, unspecified, ""}, {domain.ViolationKindTooManyRoutes, unspecified, ""}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graph := newGraph(t, tc.document)
			parts := graph.DraftParts()

			err := domain.DraftRevision{GraphRef: graph.Ref(), Kernel: parts.Kernel, Labels: parts.Labels}.VerifyPublishable(domain.DefaultGraphSizeLimit)
			if !errors.Is(err, domain.ErrUnpublishableGraph) || errors.Is(err, domain.ErrInvalidGraphDocument) {
				t.Fatalf("VerifyPublishable() error = %v, want only %v", err, domain.ErrUnpublishableGraph)
			}

			var unpublishable domain.UnpublishableGraph
			if !errors.As(err, &unpublishable) {
				t.Fatalf("VerifyPublishable() error = %v, want domain.UnpublishableGraph", err)
			}

			got := make([]violation, 0, len(unpublishable.Violations))
			for _, v := range unpublishable.Violations {
				got = append(got, violation{v.Kind, v.ElementKind, v.ElementID})

				if v.RelatedIDs != nil {
					t.Errorf("VerifyPublishable() violation %v has related IDs %v, want none", v.Kind, v.RelatedIDs)
				}
			}

			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("VerifyPublishable() violations = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestVerifyPublishableAcceptsDraftsThatCanBePublished(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		document domain.GraphDocument
	}{
		{"points labelled in only some languages, unlabelled groups, edges and externals", withLabels(venue(), map[string]map[string]string{"gate": {"en": "Gate", "ja": ""}, "lobby": {"ja": "ロビー"}})},
		{"20 points and 100 routes", chain(20, 100, 0)},
		{"external nodes and their edges are not counted", chain(20, 100, 5)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graph := newGraph(t, tc.document)
			parts := graph.DraftParts()

			if err := (domain.DraftRevision{GraphRef: graph.Ref(), Kernel: parts.Kernel, Labels: parts.Labels}).VerifyPublishable(domain.DefaultGraphSizeLimit); err != nil {
				t.Errorf("VerifyPublishable() error = %v, want nil", err)
			}
		})
	}
}

func TestVerifyPublishableAppliesTheGivenGraphSizeLimit(t *testing.T) {
	t.Parallel()

	graph := newGraph(t, chain(21, 101, 0))
	parts := graph.DraftParts()
	draft := domain.DraftRevision{GraphRef: graph.Ref(), Kernel: parts.Kernel, Labels: parts.Labels}

	if err := draft.VerifyPublishable(domain.GraphSizeLimit{Points: 21, Routes: 101}); err != nil {
		t.Errorf("VerifyPublishable() error = %v, want nil", err)
	}

	var unpublishable domain.UnpublishableGraph
	if err := draft.VerifyPublishable(domain.GraphSizeLimit{Points: 20, Routes: 101}); !errors.As(err, &unpublishable) ||
		len(unpublishable.Violations) != 1 || unpublishable.Violations[0].Kind != domain.ViolationKindTooManyPoints {
		t.Errorf("VerifyPublishable() error = %v, want only too many points", err)
	}
}

func TestDraftRevisionIDOfADocumentWithoutGatesIgnoresAnEmptyGateList(t *testing.T) {
	t.Parallel()

	document := venue()
	document.Gates = []domain.GateDesignation{}

	if got, want := newGraph(t, document).DraftRevisionID(), newGraph(t, venue()).DraftRevisionID(); got != want {
		t.Errorf("DraftRevisionID() with an empty gate list = %q, want %q", got, want)
	}
}

func TestGatesSurviveThePartsAndServeTheGatePointsOfTheRevision(t *testing.T) {
	t.Parallel()

	document := venue()
	document.Gates = []domain.GateDesignation{{NodeID: "lobby"}, {NodeID: "gate"}}
	want := []domain.GateDesignation{{NodeID: "gate"}, {NodeID: "lobby"}}

	graph := newGraph(t, document)
	if got := graph.Draft().Gates; !reflect.DeepEqual(got, want) {
		t.Errorf("Draft().Gates = %v, want %v", got, want)
	}

	restored, err := domain.RestoreGraph(graph.TenantPublicID(), graph.EventPublicID(), graph.DraftParts(), domain.Placements{}, "")
	if err != nil {
		t.Fatalf("RestoreGraph() error = %v", err)
	}

	if got := restored.Draft().Gates; !reflect.DeepEqual(got, want) {
		t.Errorf("Draft().Gates restored from parts = %v, want %v", got, want)
	}

	revision := domain.PublishedRevision{Kernel: graph.DraftParts().Kernel}
	if got := revision.GatePointIDs(); !reflect.DeepEqual(got, []string{"gate", "lobby"}) {
		t.Errorf("GatePointIDs() = %v, want [gate lobby]", got)
	}

	if got := revision.KernelGraph(); len(got.Points) != 3 || len(got.Routes) != 2 {
		t.Errorf("KernelGraph() = %+v, want the points and routes only", got)
	}
}

func TestPublishedDocumentLaysTheCurrentLayoutOverTheRevision(t *testing.T) {
	t.Parallel()

	published := venue()
	published.Gates = []domain.GateDesignation{{NodeID: "gate"}}
	parts := published.Parts()
	revision := domain.PublishedRevision{RevisionID: "0123456789abcdef", Kernel: parts.Kernel, Labels: parts.Labels}

	draft := venue()
	draft.Nodes = slices.DeleteFunc(draft.Nodes, func(n domain.Node) bool { return n.ID == "lobby" || n.ID == "north" })
	draft.Edges = slices.DeleteFunc(draft.Edges, func(e domain.Edge) bool { return e.ID == "exit" || e.ID == "aisle" })
	draft.Nodes[0].Layout = domain.Layout{X: 99, Y: 98}
	draft.Nodes = append(draft.Nodes,
		domain.Node{ID: "kiosk", Type: domain.NodeTypeGoal, Layout: domain.Layout{X: 7, Y: 7}},
		domain.Node{ID: "west", Type: domain.NodeTypeExternal, Layout: domain.Layout{X: -9, Y: 0}},
	)
	draft.Edges = append(draft.Edges, domain.Edge{ID: "side", SourceNodeID: "west", TargetNodeID: "kiosk", Direction: domain.EdgeDirectionOneWay})
	draft.Groups = append(draft.Groups, domain.Group{ID: "annex", Labels: map[string]string{"ja": "別館"}})

	got := revision.Document(draft.Parts().Layout)

	ids := func(n int, id func(int) string) []string {
		out := make([]string, n)
		for i := range n {
			out[i] = id(i)
		}

		return out
	}

	if nodes := ids(len(got.Nodes), func(i int) string { return got.Nodes[i].ID }); !reflect.DeepEqual(nodes, []string{"gate", "lobby", "south", "stage"}) {
		t.Errorf("Document() nodes = %v, want the published points and the externals still linked to them", nodes)
	}

	if edges := ids(len(got.Edges), func(i int) string { return got.Edges[i].ID }); !reflect.DeepEqual(edges, []string{"aisle", "entry", "walk"}) {
		t.Errorf("Document() edges = %v, want the published routes and the external edges to published points", edges)
	}

	if groups := ids(len(got.Groups), func(i int) string { return got.Groups[i].ID }); !reflect.DeepEqual(groups, []string{"annex", "floor", "hall"}) {
		t.Errorf("Document() groups = %v, want every group of the current layout", groups)
	}

	for _, group := range got.Groups {
		if group.ID == "annex" && group.Labels != nil {
			t.Errorf("Document() labels of a group added after publishing = %v, want none", group.Labels)
		}
	}

	for _, node := range got.Nodes {
		switch node.ID {
		case "stage":
			if node.Layout != (domain.Layout{X: 99, Y: 98}) || node.GroupID != "hall" || node.Labels["ja"] != "舞台" {
				t.Errorf("Document() stage = %+v, want the current layout with the published labels", node)
			}
		case "lobby":
			if node.Layout != (domain.Layout{}) || node.GroupID != "" || node.Type != domain.NodeTypeGoalTransitMixed {
				t.Errorf("Document() lobby = %+v, want a published point without layout", node)
			}
		}
	}

	if !reflect.DeepEqual(got.Gates, []domain.GateDesignation{{NodeID: "gate"}}) {
		t.Errorf("Document() gates = %v, want the published gates", got.Gates)
	}
}
