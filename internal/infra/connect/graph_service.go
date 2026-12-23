package connect

import (
	"context"

	graphv1 "github.com/pj-hoakari/tolo-graph-authoring/gen/tolo/graph/v1"
	"github.com/pj-hoakari/tolo-graph-authoring/gen/tolo/graph/v1/graphv1connect"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/application"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/domain"
	kernelv1 "github.com/pj-hoakari/tolo-kernel-proto/gen/tolo/kernel/v1"
)

var nodeTypes = map[graphv1.NodeType]domain.NodeType{
	graphv1.NodeType_NODE_TYPE_GOAL:               domain.NodeTypeGoal,
	graphv1.NodeType_NODE_TYPE_GOAL_TRANSIT_MIXED: domain.NodeTypeGoalTransitMixed,
	graphv1.NodeType_NODE_TYPE_TRANSIT_ONLY:       domain.NodeTypeTransitOnly,
	graphv1.NodeType_NODE_TYPE_EXTERNAL:           domain.NodeTypeExternal,
}

var edgeDirections = map[graphv1.EdgeDirection]domain.EdgeDirection{
	graphv1.EdgeDirection_EDGE_DIRECTION_ONE_WAY:   domain.EdgeDirectionOneWay,
	graphv1.EdgeDirection_EDGE_DIRECTION_BOTH_WAYS: domain.EdgeDirectionBothWays,
}

var protoViolationKinds = map[domain.ViolationKind]graphv1.ViolationKind{
	domain.ViolationKindEmptyNodeID:                            graphv1.ViolationKind_VIOLATION_KIND_EMPTY_NODE_ID,
	domain.ViolationKindDuplicateNodeID:                        graphv1.ViolationKind_VIOLATION_KIND_DUPLICATE_NODE_ID,
	domain.ViolationKindNodeWithoutType:                        graphv1.ViolationKind_VIOLATION_KIND_NODE_WITHOUT_TYPE,
	domain.ViolationKindNonFiniteNodeLayout:                    graphv1.ViolationKind_VIOLATION_KIND_NON_FINITE_NODE_LAYOUT,
	domain.ViolationKindEmptyGroupID:                           graphv1.ViolationKind_VIOLATION_KIND_EMPTY_GROUP_ID,
	domain.ViolationKindDuplicateGroupID:                       graphv1.ViolationKind_VIOLATION_KIND_DUPLICATE_GROUP_ID,
	domain.ViolationKindNonFiniteGroupLayout:                   graphv1.ViolationKind_VIOLATION_KIND_NON_FINITE_GROUP_LAYOUT,
	domain.ViolationKindExternalNodeInGroup:                    graphv1.ViolationKind_VIOLATION_KIND_EXTERNAL_NODE_IN_GROUP,
	domain.ViolationKindMissingGroup:                           graphv1.ViolationKind_VIOLATION_KIND_MISSING_GROUP,
	domain.ViolationKindMissingParentGroup:                     graphv1.ViolationKind_VIOLATION_KIND_MISSING_PARENT_GROUP,
	domain.ViolationKindGroupCycle:                             graphv1.ViolationKind_VIOLATION_KIND_GROUP_CYCLE,
	domain.ViolationKindEmptyEdgeID:                            graphv1.ViolationKind_VIOLATION_KIND_EMPTY_EDGE_ID,
	domain.ViolationKindDuplicateEdgeID:                        graphv1.ViolationKind_VIOLATION_KIND_DUPLICATE_EDGE_ID,
	domain.ViolationKindEdgeWithoutDirection:                   graphv1.ViolationKind_VIOLATION_KIND_EDGE_WITHOUT_DIRECTION,
	domain.ViolationKindMissingNode:                            graphv1.ViolationKind_VIOLATION_KIND_MISSING_NODE,
	domain.ViolationKindEdgeBetweenExternalNodes:               graphv1.ViolationKind_VIOLATION_KIND_EDGE_BETWEEN_EXTERNAL_NODES,
	domain.ViolationKindSelfLoopEdge:                           graphv1.ViolationKind_VIOLATION_KIND_SELF_LOOP_EDGE,
	domain.ViolationKindExternalNodeWithoutEdge:                graphv1.ViolationKind_VIOLATION_KIND_EXTERNAL_NODE_WITHOUT_EDGE,
	domain.ViolationKindNodeWithoutRoute:                       graphv1.ViolationKind_VIOLATION_KIND_NODE_WITHOUT_ROUTE,
	domain.ViolationKindGroupWithoutMembers:                    graphv1.ViolationKind_VIOLATION_KIND_GROUP_WITHOUT_MEMBERS,
	domain.ViolationKindGraphWithoutPoint:                      graphv1.ViolationKind_VIOLATION_KIND_GRAPH_WITHOUT_POINT,
	domain.ViolationKindPointWithoutLabel:                      graphv1.ViolationKind_VIOLATION_KIND_POINT_WITHOUT_LABEL,
	domain.ViolationKindTooManyPoints:                          graphv1.ViolationKind_VIOLATION_KIND_TOO_MANY_POINTS,
	domain.ViolationKindTooManyRoutes:                          graphv1.ViolationKind_VIOLATION_KIND_TOO_MANY_ROUTES,
	domain.ViolationKindMissingGateNode:                        graphv1.ViolationKind_VIOLATION_KIND_MISSING_GATE_NODE,
	domain.ViolationKindExternalNodeAsGate:                     graphv1.ViolationKind_VIOLATION_KIND_EXTERNAL_NODE_AS_GATE,
	domain.ViolationKindDuplicateGate:                          graphv1.ViolationKind_VIOLATION_KIND_DUPLICATE_GATE,
	domain.ViolationKindDirectionChangeableWithoutBothWays:     graphv1.ViolationKind_VIOLATION_KIND_DIRECTION_CHANGEABLE_WITHOUT_BOTH_WAYS,
	domain.ViolationKindDirectionChangeableExternalEdge:        graphv1.ViolationKind_VIOLATION_KIND_DIRECTION_CHANGEABLE_EXTERNAL_EDGE,
	domain.ViolationKindInvalidCapacityHint:                    graphv1.ViolationKind_VIOLATION_KIND_INVALID_CAPACITY_HINT,
	domain.ViolationKindCapacityHintExternalEdge:               graphv1.ViolationKind_VIOLATION_KIND_CAPACITY_HINT_EXTERNAL_EDGE,
}

var protoElementKinds = map[domain.ElementKind]graphv1.ElementKind{
	domain.ElementKindNode:  graphv1.ElementKind_ELEMENT_KIND_NODE,
	domain.ElementKindGroup: graphv1.ElementKind_ELEMENT_KIND_GROUP,
	domain.ElementKindEdge:  graphv1.ElementKind_ELEMENT_KIND_EDGE,
	domain.ElementKindGate:  graphv1.ElementKind_ELEMENT_KIND_GATE,
}

var (
	protoNodeTypes      = inverted(nodeTypes)
	protoEdgeDirections = inverted(edgeDirections)
)

func inverted[K, V comparable](m map[K]V) map[V]K {
	inverse := make(map[V]K, len(m))
	for k, v := range m {
		inverse[v] = k
	}

	return inverse
}

type GraphService struct {
	graphv1connect.UnimplementedGraphAuthoringServiceHandler
	graphService application.GraphUseCases
}

func NewGraphService(graphService application.GraphUseCases) *GraphService {
	return &GraphService{
		UnimplementedGraphAuthoringServiceHandler: graphv1connect.UnimplementedGraphAuthoringServiceHandler{},
		graphService: graphService,
	}
}

func (s *GraphService) SaveGraph(ctx context.Context, req *graphv1.SaveGraphRequest) (*graphv1.GraphMeta, error) {
	graph, err := s.graphService.SaveGraph(ctx, application.SaveGraphInput{
		EventPublicID: req.GetEventId(),
		Document:      graphDocumentFromProto(req.GetDocument()),
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return graphMetaToProto(graph.Meta()), nil
}

func (s *GraphService) MapObservationPoint(
	ctx context.Context, req *graphv1.MapObservationPointRequest,
) (*graphv1.MapObservationPointResponse, error) {
	mapped, err := s.graphService.MapObservationPoint(ctx, application.MapObservationPointInput{
		EventPublicID: req.GetEventId(),
		Mapping:       observationPointMappingFromProto(req.GetMapping()),
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return &graphv1.MapObservationPointResponse{
		Mapping: observationPointMappingToProto(mapped.Mapping),
		Meta:    graphMetaToProto(mapped.Meta),
	}, nil
}

func (s *GraphService) UnmapObservationPoint(
	ctx context.Context, req *graphv1.UnmapObservationPointRequest,
) (*graphv1.UnmapObservationPointResponse, error) {
	meta, err := s.graphService.UnmapObservationPoint(ctx, application.UnmapObservationPointInput{
		EventPublicID:      req.GetEventId(),
		ObservationPointID: req.GetObservationPointId(),
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return &graphv1.UnmapObservationPointResponse{Meta: graphMetaToProto(meta)}, nil
}

func (s *GraphService) AddQrLocation(
	ctx context.Context, req *graphv1.AddQrLocationRequest,
) (*graphv1.AddQrLocationResponse, error) {
	placed, err := s.graphService.AddQrLocation(ctx, application.AddQrLocationInput{
		EventPublicID: req.GetEventId(),
		QrLocation:    qrLocationFromProto(req.GetQrLocation()),
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return &graphv1.AddQrLocationResponse{
		QrLocation: qrLocationToProto(placed.QrLocation),
		Meta:       graphMetaToProto(placed.Meta),
	}, nil
}

func (s *GraphService) UpdateQrLocation(
	ctx context.Context, req *graphv1.UpdateQrLocationRequest,
) (*graphv1.UpdateQrLocationResponse, error) {
	placed, err := s.graphService.UpdateQrLocation(ctx, application.UpdateQrLocationInput{
		EventPublicID: req.GetEventId(),
		QrLocation:    qrLocationFromProto(req.GetQrLocation()),
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return &graphv1.UpdateQrLocationResponse{
		QrLocation: qrLocationToProto(placed.QrLocation),
		Meta:       graphMetaToProto(placed.Meta),
	}, nil
}

func (s *GraphService) RemoveQrLocation(
	ctx context.Context, req *graphv1.RemoveQrLocationRequest,
) (*graphv1.RemoveQrLocationResponse, error) {
	meta, err := s.graphService.RemoveQrLocation(ctx, application.RemoveQrLocationInput{
		EventPublicID: req.GetEventId(),
		QrLocationID:  req.GetQrLocationId(),
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return &graphv1.RemoveQrLocationResponse{Meta: graphMetaToProto(meta)}, nil
}

func (s *GraphService) SaveGuideMapLayout(ctx context.Context, req *graphv1.SaveGuideMapLayoutRequest) (*graphv1.GraphMeta, error) {
	meta, err := s.graphService.SaveGuideMapLayout(ctx, application.SaveGuideMapLayoutInput{
		EventPublicID:  req.GetEventId(),
		GuideMapLayout: guideMapLayoutFromProto(req.GetGuideMapLayout()),
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return graphMetaToProto(meta), nil
}

func (s *GraphService) PublishRevision(ctx context.Context, req *graphv1.PublishRevisionRequest) (*graphv1.GraphMeta, error) {
	published, err := s.graphService.PublishRevision(ctx, application.PublishRevisionInput{EventPublicID: req.GetEventId()})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return &graphv1.GraphMeta{
		EventId:         published.EventPublicID,
		RevisionId:      published.RevisionID,
		DraftRevisionId: published.RevisionID,
	}, nil
}

func (s *GraphService) GetGraph(ctx context.Context, req *graphv1.GetGraphRequest) (*graphv1.GetGraphResponse, error) {
	graph, err := s.graphService.GetGraph(ctx, application.GetGraphInput{EventPublicID: req.GetEventId()})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return &graphv1.GetGraphResponse{
		Meta:                     graphMetaToProto(graph.Meta()),
		Document:                 graphDocumentToProto(graph.Draft()),
		ObservationPointMappings: observationPointMappingsToProto(graph.Placements().Mappings),
		QrLocations:              qrLocationsToProto(graph.Placements().QrLocations),
		GuideMapLayout:           guideMapLayoutToProto(graph.Placements().GuideMap),
	}, nil
}

func (s *GraphService) GetPublishedGraph(
	ctx context.Context, req *graphv1.GetPublishedGraphRequest,
) (*graphv1.GetPublishedGraphResponse, error) {
	published, err := s.graphService.GetPublishedGraph(ctx, application.GetPublishedGraphInput{EventPublicID: req.GetEventId()})
	if err != nil {
		return nil, connectError(ctx, err)
	}

	return &graphv1.GetPublishedGraphResponse{RevisionId: published.RevisionID, Document: graphDocumentToProto(published.Document)}, nil
}

func graphMetaToProto(meta domain.GraphMeta) *graphv1.GraphMeta {
	return &graphv1.GraphMeta{
		EventId:         meta.EventPublicID,
		RevisionId:      meta.RevisionID,
		DraftRevisionId: meta.DraftRevisionID,
	}
}

func graphDocumentFromProto(document *graphv1.GraphDocument) *domain.GraphDocument {
	if document == nil {
		return nil
	}

	nodes := make([]domain.Node, 0, len(document.GetNodes()))
	for _, node := range document.GetNodes() {
		nodes = append(nodes, domain.Node{
			ID:      node.GetNodeId(),
			Type:    nodeTypes[node.GetNodeType()],
			Labels:  node.GetLabels(),
			GroupID: node.GetGroupId(),
			Layout:  layoutFromProto(node.GetLayout()),
		})
	}

	groups := make([]domain.Group, 0, len(document.GetGroups()))
	for _, group := range document.GetGroups() {
		groups = append(groups, domain.Group{
			ID:            group.GetGroupId(),
			Labels:        group.GetLabels(),
			ParentGroupID: group.GetParentGroupId(),
			MinWidth:      group.MinWidth,
			MinHeight:     group.MinHeight,
			Layout:        layoutFromProto(group.GetLayout()),
		})
	}

	edges := make([]domain.Edge, 0, len(document.GetEdges()))
	for _, edge := range document.GetEdges() {
		edges = append(edges, domain.Edge{
			ID:                  edge.GetEdgeId(),
			SourceNodeID:        edge.GetSourceNodeId(),
			TargetNodeID:        edge.GetTargetNodeId(),
			Direction:           edgeDirections[edge.GetDirection()],
			Label:               edge.Label,
			DirectionChangeable: edge.GetDirectionChangeable(),
			CapacityHint:        edge.CapacityHint,
		})
	}

	gates := make([]domain.GateDesignation, 0, len(document.GetGates()))
	for _, gate := range document.GetGates() {
		gates = append(gates, domain.GateDesignation{NodeID: gate.GetNodeId()})
	}

	return &domain.GraphDocument{Nodes: nodes, Groups: groups, Edges: edges, Gates: gates}
}

func graphDocumentToProto(document domain.GraphDocument) *graphv1.GraphDocument {
	nodes := make([]*graphv1.GraphNode, 0, len(document.Nodes))
	for _, node := range document.Nodes {
		nodes = append(nodes, &graphv1.GraphNode{
			NodeId:   node.ID,
			NodeType: protoNodeTypes[node.Type],
			Labels:   node.Labels,
			GroupId:  node.GroupID,
			Layout:   layoutToProto(node.Layout),
		})
	}

	groups := make([]*graphv1.NodeGroup, 0, len(document.Groups))
	for _, group := range document.Groups {
		groups = append(groups, &graphv1.NodeGroup{
			GroupId:       group.ID,
			Labels:        group.Labels,
			Layout:        layoutToProto(group.Layout),
			ParentGroupId: group.ParentGroupID,
			MinWidth:      group.MinWidth,
			MinHeight:     group.MinHeight,
		})
	}

	edges := make([]*graphv1.GraphEdge, 0, len(document.Edges))
	for _, edge := range document.Edges {
		edges = append(edges, &graphv1.GraphEdge{
			EdgeId:              edge.ID,
			SourceNodeId:        edge.SourceNodeID,
			TargetNodeId:        edge.TargetNodeID,
			Direction:           protoEdgeDirections[edge.Direction],
			Label:               edge.Label,
			DirectionChangeable: edge.DirectionChangeable,
			CapacityHint:        edge.CapacityHint,
		})
	}

	gates := make([]*graphv1.GateDesignation, 0, len(document.Gates))
	for _, gate := range document.Gates {
		gates = append(gates, &graphv1.GateDesignation{NodeId: gate.NodeID})
	}

	return &graphv1.GraphDocument{Nodes: nodes, Groups: groups, Edges: edges, Gates: gates}
}

func layoutToProto(layout domain.Layout) *graphv1.Layout {
	return &graphv1.Layout{X: layout.X, Y: layout.Y, Width: layout.Width, Height: layout.Height}
}

func layoutFromProto(layout *graphv1.Layout) domain.Layout {
	if layout == nil {
		return domain.Layout{X: 0, Y: 0, Width: nil, Height: nil}
	}

	return domain.Layout{
		X:      layout.GetX(),
		Y:      layout.GetY(),
		Width:  layout.Width,
		Height: layout.Height,
	}
}

func observationPointMappingFromProto(mapping *graphv1.ObservationPointMapping) domain.ObservationPointMapping {
	return domain.ObservationPointMapping{ObservationPointID: mapping.GetObservationPointId(), Anchor: graphAnchorFromProto(mapping.GetAnchor())}
}

func observationPointMappingToProto(mapping domain.ObservationPointMapping) *graphv1.ObservationPointMapping {
	return &graphv1.ObservationPointMapping{ObservationPointId: mapping.ObservationPointID, Anchor: graphAnchorToProto(mapping.Anchor)}
}

func observationPointMappingsToProto(mappings []domain.ObservationPointMapping) []*graphv1.ObservationPointMapping {
	converted := make([]*graphv1.ObservationPointMapping, 0, len(mappings))
	for _, mapping := range mappings {
		converted = append(converted, observationPointMappingToProto(mapping))
	}

	return converted
}

func qrLocationFromProto(location *graphv1.QrLocation) domain.QrLocation {
	return domain.QrLocation{
		ID:     location.GetQrLocationId(),
		Name:   location.GetName(),
		Kind:   location.GetKind(),
		Anchor: graphAnchorFromProto(location.GetAnchor()),
	}
}

func qrLocationToProto(location domain.QrLocation) *graphv1.QrLocation {
	return &graphv1.QrLocation{
		QrLocationId: location.ID,
		Name:         location.Name,
		Kind:         location.Kind,
		Anchor:       graphAnchorToProto(location.Anchor),
	}
}

func qrLocationsToProto(locations []domain.QrLocation) []*graphv1.QrLocation {
	converted := make([]*graphv1.QrLocation, 0, len(locations))
	for _, location := range locations {
		converted = append(converted, qrLocationToProto(location))
	}

	return converted
}

func graphAnchorFromProto(anchor *kernelv1.GraphAnchor) domain.GraphAnchor {
	graphAnchor := domain.GraphAnchor{Kind: domain.AnchorKindUnspecified, ElementID: "", RoutePosition: nil}
	if anchor != nil {
		graphAnchor.RoutePosition = anchor.RoutePosition
	}

	switch target := anchor.GetTarget().(type) {
	case *kernelv1.GraphAnchor_PointId:
		graphAnchor.Kind, graphAnchor.ElementID = domain.AnchorKindPoint, target.PointId
	case *kernelv1.GraphAnchor_RouteId:
		graphAnchor.Kind, graphAnchor.ElementID = domain.AnchorKindRoute, target.RouteId
	}

	return graphAnchor
}

func graphAnchorToProto(graphAnchor domain.GraphAnchor) *kernelv1.GraphAnchor {
	anchor := &kernelv1.GraphAnchor{Target: nil, RoutePosition: graphAnchor.RoutePosition}

	switch graphAnchor.Kind {
	case domain.AnchorKindPoint:
		anchor.Target = &kernelv1.GraphAnchor_PointId{PointId: graphAnchor.ElementID}
	case domain.AnchorKindRoute:
		anchor.Target = &kernelv1.GraphAnchor_RouteId{RouteId: graphAnchor.ElementID}
	case domain.AnchorKindUnspecified:
	}

	return anchor
}
