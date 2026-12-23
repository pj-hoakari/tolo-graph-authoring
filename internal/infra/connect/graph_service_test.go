package connect

import (
	"context"
	"errors"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	connectrpc "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/proto"

	internaljwt "github.com/pj-hoakari/internal-jwt-handling"
	"github.com/pj-hoakari/internal-jwt-handling/jwtgen"

	tenantv1 "github.com/pj-hoakari/tolo-tenant-management/gen/tolo/tenant/v1"

	graphv1 "github.com/pj-hoakari/tolo-graph-authoring/gen/tolo/graph/v1"
	"github.com/pj-hoakari/tolo-graph-authoring/gen/tolo/graph/v1/graphv1connect"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/application"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/domain"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/repository"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/tenantctx"
	kernelv1 "github.com/pj-hoakari/tolo-kernel-proto/gen/tolo/kernel/v1"
)

type nopGraphRepository struct{}

func (nopGraphRepository) FindByEventPublicID(context.Context, string, string) (domain.Graph, error) {
	return domain.Graph{}, repository.ErrGraphNotFound
}

func (nopGraphRepository) FindByEventPublicIDForUpdate(context.Context, string, string) (domain.Graph, error) {
	return domain.Graph{}, repository.ErrGraphNotFound
}

func (nopGraphRepository) FindDraftKernelForUpdate(context.Context, string, string) (domain.DraftKernel, error) {
	return domain.DraftKernel{}, repository.ErrGraphNotFound
}

func (nopGraphRepository) Save(context.Context, domain.Graph) error { return nil }

func (nopGraphRepository) FindDraftRevisionForUpdate(context.Context, string, string) (domain.DraftRevision, error) {
	return domain.DraftRevision{}, repository.ErrGraphNotFound
}

func (nopGraphRepository) SaveDraftRevisionID(context.Context, domain.GraphRef, string) error {
	return nil
}

func (nopGraphRepository) Publish(context.Context, domain.GraphRef, domain.Placements) error {
	return nil
}

func (nopGraphRepository) FindRevision(context.Context, string, string) (domain.PublishedRevision, error) {
	return domain.PublishedRevision{}, repository.ErrRevisionNotFound
}

func (nopGraphRepository) FindCurrentRevision(context.Context, string) (domain.PublishedRevision, error) {
	return domain.PublishedRevision{}, repository.ErrGraphNotFound
}

func (nopGraphRepository) FindLayout(context.Context, domain.GraphRef) (domain.GraphLayout, error) {
	return domain.GraphLayout{}, repository.ErrGraphNotFound
}

func (nopGraphRepository) SaveObservationPointMapping(context.Context, domain.GraphRef, domain.ObservationPointMapping) error {
	return nil
}

func (nopGraphRepository) RemoveObservationPointMapping(context.Context, domain.GraphRef, string) error {
	return nil
}

func (nopGraphRepository) FindPlacements(context.Context, domain.GraphRef) (domain.Placements, error) {
	return domain.Placements{}, nil
}

func (nopGraphRepository) AddQrLocation(context.Context, domain.GraphRef, domain.QrLocation) error {
	return nil
}

func (nopGraphRepository) UpdateQrLocation(context.Context, domain.GraphRef, domain.QrLocation) error {
	return nil
}

func (nopGraphRepository) RemoveQrLocation(context.Context, domain.GraphRef, string) error {
	return nil
}

func (nopGraphRepository) SaveGuideMapLayout(context.Context, domain.GraphRef, domain.GuideMapLayout) error {
	return nil
}

type inlineTransactor struct{}

func (inlineTransactor) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type callerTenantEvents struct{}

func (callerTenantEvents) FindEvent(ctx context.Context, eventPublicID string) (domain.Event, error) {
	tenantPublicID, _ := tenantctx.TenantPublicIDFromContext(ctx)

	return domain.NewEvent(eventPublicID, tenantPublicID, false), nil
}

func newTestGraphService() *application.GraphService {
	return application.NewGraphService(nopGraphRepository{}, inlineTransactor{}, callerTenantEvents{})
}

func TestSaveGraph(t *testing.T) {
	t.Parallel()

	authorization, keys := mintEventAccessJWT(t, "a1b2c3d4e5f60718", "fedcba9876543210")
	httpServer := httptest.NewServer(newTestHandler(t, keys, newTestGraphService()))
	t.Cleanup(httpServer.Close)
	client := graphv1connect.NewGraphAuthoringServiceClient(connectrpc.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	save := func(eventID string) (*graphv1.GraphMeta, error) {
		req := &graphv1.SaveGraphRequest{
			EventId: eventID,
			Document: &graphv1.GraphDocument{
				Nodes: []*graphv1.GraphNode{{NodeId: "n1", NodeType: graphv1.NodeType_NODE_TYPE_GOAL}, {NodeId: "n2", NodeType: graphv1.NodeType_NODE_TYPE_GOAL}},
				Edges: []*graphv1.GraphEdge{{EdgeId: "e1", SourceNodeId: "n1", TargetNodeId: "n2", Direction: graphv1.EdgeDirection_EDGE_DIRECTION_BOTH_WAYS}},
			},
		}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		return client.SaveGraph(ctx, req)
	}

	t.Run("saves the draft of the token's event", func(t *testing.T) {
		t.Parallel()

		res, err := save("fedcba9876543210")
		if err != nil {
			t.Fatalf("SaveGraph() error = %v", err)
		}

		if got, want := res.GetEventId(), "fedcba9876543210"; got != want {
			t.Errorf("EventId = %q, want %q", got, want)
		}

		if res.GetDraftRevisionId() == "" {
			t.Error("DraftRevisionId is empty, want the new draft revision")
		}
	})

	t.Run("returns the same meta when the same document is saved again", func(t *testing.T) {
		t.Parallel()

		first, err := save("fedcba9876543210")
		if err != nil {
			t.Fatalf("first SaveGraph() error = %v", err)
		}

		second, err := save("fedcba9876543210")
		if err != nil {
			t.Fatalf("second SaveGraph() error = %v", err)
		}

		if !proto.Equal(first, second) {
			t.Errorf("second GraphMeta = %v, want %v", second, first)
		}
	})

	t.Run("rejects another event", func(t *testing.T) {
		t.Parallel()

		_, err := save("0123456789abcdef")
		if got, want := connectrpc.CodeOf(err), connectrpc.CodePermissionDenied; got != want {
			t.Fatalf("SaveGraph() error code = %v, want %v", got, want)
		}
	})

	t.Run("rejects a structurally invalid document", func(t *testing.T) {
		t.Parallel()

		req := &graphv1.SaveGraphRequest{
			EventId: "fedcba9876543210",
			Document: &graphv1.GraphDocument{
				Nodes:  []*graphv1.GraphNode{{NodeId: "outside", NodeType: graphv1.NodeType_NODE_TYPE_EXTERNAL, GroupId: "floor"}},
				Groups: []*graphv1.NodeGroup{{GroupId: "floor"}},
			},
		}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		_, err := client.SaveGraph(ctx, req)
		if got, want := connectrpc.CodeOf(err), connectrpc.CodeInvalidArgument; got != want {
			t.Fatalf("SaveGraph() error code = %v, want %v", got, want)
		}

		var connectErr *connectrpc.Error
		if !errors.As(err, &connectErr) || len(connectErr.Details()) != 1 {
			t.Fatalf("SaveGraph() error = %v, want one error detail", err)
		}

		got, detailErr := connectproto.UnmarshalErrorDetail(connectErr.Details()[0])
		if detailErr != nil {
			t.Fatalf("UnmarshalErrorDetail() error = %v", detailErr)
		}

		want := &graphv1.GraphViolations{Violations: []*graphv1.GraphViolation{
			{
				Kind:        graphv1.ViolationKind_VIOLATION_KIND_EXTERNAL_NODE_IN_GROUP,
				ElementKind: graphv1.ElementKind_ELEMENT_KIND_NODE,
				ElementId:   "outside",
				RelatedIds:  []string{"floor"},
			},
			{
				Kind:        graphv1.ViolationKind_VIOLATION_KIND_EXTERNAL_NODE_WITHOUT_EDGE,
				ElementKind: graphv1.ElementKind_ELEMENT_KIND_NODE,
				ElementId:   "outside",
			},
		}}
		if !proto.Equal(got, want) {
			t.Errorf("SaveGraph() error detail = %v, want %v", got, want)
		}
	})

	t.Run("reports gate designations that the document cannot hold", func(t *testing.T) {
		t.Parallel()

		req := &graphv1.SaveGraphRequest{
			EventId: "fedcba9876543210",
			Document: &graphv1.GraphDocument{
				Nodes: []*graphv1.GraphNode{
					{NodeId: "n1", NodeType: graphv1.NodeType_NODE_TYPE_GOAL},
					{NodeId: "n2", NodeType: graphv1.NodeType_NODE_TYPE_GOAL},
					{NodeId: "outside", NodeType: graphv1.NodeType_NODE_TYPE_EXTERNAL},
				},
				Edges: []*graphv1.GraphEdge{
					{EdgeId: "e1", SourceNodeId: "n1", TargetNodeId: "n2", Direction: graphv1.EdgeDirection_EDGE_DIRECTION_BOTH_WAYS},
					{EdgeId: "in", SourceNodeId: "outside", TargetNodeId: "n1", Direction: graphv1.EdgeDirection_EDGE_DIRECTION_ONE_WAY},
				},
				Gates: []*graphv1.GateDesignation{{NodeId: "n1"}, {NodeId: "n1"}, {NodeId: "outside"}, {NodeId: "missing"}},
			},
		}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		_, err := client.SaveGraph(ctx, req)
		if got, want := connectrpc.CodeOf(err), connectrpc.CodeInvalidArgument; got != want {
			t.Fatalf("SaveGraph() error code = %v, want %v", got, want)
		}

		var connectErr *connectrpc.Error
		if !errors.As(err, &connectErr) || len(connectErr.Details()) != 1 {
			t.Fatalf("SaveGraph() error = %v, want one error detail", err)
		}

		got, detailErr := connectproto.UnmarshalErrorDetail(connectErr.Details()[0])
		if detailErr != nil {
			t.Fatalf("UnmarshalErrorDetail() error = %v", detailErr)
		}

		gate := graphv1.ElementKind_ELEMENT_KIND_GATE

		want := &graphv1.GraphViolations{Violations: []*graphv1.GraphViolation{
			{Kind: graphv1.ViolationKind_VIOLATION_KIND_DUPLICATE_GATE, ElementKind: gate, ElementId: "n1"},
			{Kind: graphv1.ViolationKind_VIOLATION_KIND_EXTERNAL_NODE_AS_GATE, ElementKind: gate, ElementId: "outside"},
			{Kind: graphv1.ViolationKind_VIOLATION_KIND_MISSING_GATE_NODE, ElementKind: gate, ElementId: "missing"},
		}}
		if !proto.Equal(got, want) {
			t.Errorf("SaveGraph() error detail = %v, want %v", got, want)
		}
	})

	t.Run("reports direction changeable edges and capacity hints that the document cannot hold", func(t *testing.T) {
		t.Parallel()

		req := &graphv1.SaveGraphRequest{
			EventId: "fedcba9876543210",
			Document: &graphv1.GraphDocument{
				Nodes: []*graphv1.GraphNode{
					{NodeId: "n1", NodeType: graphv1.NodeType_NODE_TYPE_GOAL},
					{NodeId: "n2", NodeType: graphv1.NodeType_NODE_TYPE_GOAL},
					{NodeId: "outside", NodeType: graphv1.NodeType_NODE_TYPE_EXTERNAL},
				},
				Edges: []*graphv1.GraphEdge{
					{EdgeId: "one-way", SourceNodeId: "n1", TargetNodeId: "n2", Direction: graphv1.EdgeDirection_EDGE_DIRECTION_ONE_WAY, DirectionChangeable: true},
					{EdgeId: "fixed", SourceNodeId: "n2", TargetNodeId: "n1", Direction: graphv1.EdgeDirection_EDGE_DIRECTION_BOTH_WAYS, CapacityHint: proto.Float64(20)},
					{EdgeId: "empty", SourceNodeId: "n1", TargetNodeId: "n2", Direction: graphv1.EdgeDirection_EDGE_DIRECTION_BOTH_WAYS, DirectionChangeable: true, CapacityHint: proto.Float64(0)},
					{EdgeId: "in", SourceNodeId: "outside", TargetNodeId: "n1", Direction: graphv1.EdgeDirection_EDGE_DIRECTION_BOTH_WAYS, DirectionChangeable: true, CapacityHint: proto.Float64(20)},
				},
			},
		}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		_, err := client.SaveGraph(ctx, req)
		if got, want := connectrpc.CodeOf(err), connectrpc.CodeInvalidArgument; got != want {
			t.Fatalf("SaveGraph() error code = %v, want %v", got, want)
		}

		var connectErr *connectrpc.Error
		if !errors.As(err, &connectErr) || len(connectErr.Details()) != 1 {
			t.Fatalf("SaveGraph() error = %v, want one error detail", err)
		}

		got, detailErr := connectproto.UnmarshalErrorDetail(connectErr.Details()[0])
		if detailErr != nil {
			t.Fatalf("UnmarshalErrorDetail() error = %v", detailErr)
		}

		edge := graphv1.ElementKind_ELEMENT_KIND_EDGE

		want := &graphv1.GraphViolations{Violations: []*graphv1.GraphViolation{
			{Kind: graphv1.ViolationKind_VIOLATION_KIND_DIRECTION_CHANGEABLE_WITHOUT_BOTH_WAYS, ElementKind: edge, ElementId: "one-way"},
			{Kind: graphv1.ViolationKind_VIOLATION_KIND_INVALID_CAPACITY_HINT, ElementKind: edge, ElementId: "empty"},
			{Kind: graphv1.ViolationKind_VIOLATION_KIND_DIRECTION_CHANGEABLE_EXTERNAL_EDGE, ElementKind: edge, ElementId: "in"},
			{Kind: graphv1.ViolationKind_VIOLATION_KIND_CAPACITY_HINT_EXTERNAL_EDGE, ElementKind: edge, ElementId: "in"},
		}}
		if !proto.Equal(got, want) {
			t.Errorf("SaveGraph() error detail = %v, want %v", got, want)
		}
	})
}

func TestGraphDocumentFromProtoKeepsExternalNodesAndNestedGroups(t *testing.T) {
	t.Parallel()

	size := func(v float64) *float64 { return &v }

	got := graphDocumentFromProto(&graphv1.GraphDocument{
		Nodes: []*graphv1.GraphNode{
			{NodeId: "outside", NodeType: graphv1.NodeType_NODE_TYPE_EXTERNAL, Layout: &graphv1.Layout{X: -10, Y: 0}},
			{NodeId: "gate", NodeType: graphv1.NodeType_NODE_TYPE_TRANSIT_ONLY, GroupId: "hall"},
		},
		Groups: []*graphv1.NodeGroup{
			{GroupId: "floor", MinWidth: size(300), MinHeight: size(200)},
			{GroupId: "hall", ParentGroupId: "floor"},
		},
		Gates: []*graphv1.GateDesignation{{NodeId: "gate"}},
	})

	want := &domain.GraphDocument{
		Nodes: []domain.Node{
			{ID: "outside", Type: domain.NodeTypeExternal, Layout: domain.Layout{X: -10, Y: 0}},
			{ID: "gate", Type: domain.NodeTypeTransitOnly, GroupID: "hall"},
		},
		Groups: []domain.Group{
			{ID: "floor", MinWidth: size(300), MinHeight: size(200)},
			{ID: "hall", ParentGroupID: "floor"},
		},
		Edges: []domain.Edge{},
		Gates: []domain.GateDesignation{{NodeID: "gate"}},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("graphDocumentFromProto() = %+v, want %+v", got, want)
	}
}

func TestPublishRevisionAnswersMissingDraftWithNotFound(t *testing.T) {
	t.Parallel()

	authorization, keys := mintEventAccessJWT(t, "a1b2c3d4e5f60718", "fedcba9876543210")
	httpServer := httptest.NewServer(newTestHandler(t, keys, newTestGraphService()))
	t.Cleanup(httpServer.Close)
	client := graphv1connect.NewGraphAuthoringServiceClient(connectrpc.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	req := &graphv1.PublishRevisionRequest{EventId: "fedcba9876543210"}
	ctx, info := connectrpc.NewClientContext(context.Background())
	info.RequestHeader().Set("Authorization", authorization)

	_, err := client.PublishRevision(ctx, req)
	if got, want := connectrpc.CodeOf(err), connectrpc.CodeNotFound; got != want {
		t.Fatalf("PublishRevision() error code = %v, want %v", got, want)
	}
}

func TestSaveGraphVerifiesEventWithTenantManagement(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		event *tenantv1.Event
		err   error
		want  connectrpc.Code
	}{
		{"open event", tenantEvent(tenantv1.EventStatus_EVENT_STATUS_OPEN), nil, 0},
		{"unknown event", nil, nil, connectrpc.CodeFailedPrecondition},
		{"archived event", tenantEvent(tenantv1.EventStatus_EVENT_STATUS_ARCHIVED), nil, connectrpc.CodeFailedPrecondition},
		{"tenant management unavailable", nil, connectrpc.NewError(connectrpc.CodeUnavailable, "down"), connectrpc.CodeInternal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			service := &fakeTenantService{event: tt.event, err: tt.err, authorizations: make(chan string, 1)}
			tenantServer := newTenantServer(t, service)

			graphs := application.NewGraphService(nopGraphRepository{}, inlineTransactor{}, NewTenantClient(tenantServer.Client(), tenantServer.URL))
			authorization, keys := mintEventAccessJWT(t, "a1b2c3d4e5f60718", "fedcba9876543210")

			_, err := saveGraphThrough(t, newTestHandler(t, keys, graphs), authorization)
			if got := connectrpc.CodeOf(err); err != nil && got != tt.want || err == nil && tt.want != 0 {
				t.Fatalf("SaveGraph() error = %v, want code %v", err, tt.want)
			}

			select {
			case got := <-service.authorizations:
				if got != authorization {
					t.Errorf("Authorization sent to tenant management = %q, want the caller's %q", got, authorization)
				}
			default:
				t.Error("tenant management was not consulted")
			}
		})
	}
}

type draftGraphRepository struct {
	nopGraphRepository

	draft domain.GraphDocument
}

func (r draftGraphRepository) FindDraftKernelForUpdate(_ context.Context, tenantPublicID, eventPublicID string) (domain.DraftKernel, error) {
	graph, err := domain.NewGraph(tenantPublicID, eventPublicID, r.draft)

	return domain.DraftKernel{GraphRef: graph.Ref(), Kernel: graph.DraftParts().Kernel, DocumentHash: graph.DocumentHash()}, err
}

func (r draftGraphRepository) FindDraftRevisionForUpdate(_ context.Context, tenantPublicID, eventPublicID string) (domain.DraftRevision, error) {
	graph, err := domain.NewGraph(tenantPublicID, eventPublicID, r.draft)
	parts := graph.DraftParts()

	return domain.DraftRevision{GraphRef: graph.Ref(), RevisionID: graph.DraftRevisionID(), Kernel: parts.Kernel, Labels: parts.Labels}, err
}

func TestPublishRevisionRejectsUnpublishableDraftWithFailedPrecondition(t *testing.T) {
	t.Parallel()

	authorization, keys := mintEventAccessJWT(t, "a1b2c3d4e5f60718", "fedcba9876543210")
	graphs := application.NewGraphService(draftGraphRepository{
		nopGraphRepository: nopGraphRepository{},
		draft: domain.GraphDocument{
			Nodes: []domain.Node{{ID: "gate", Type: domain.NodeTypeTransitOnly, Labels: map[string]string{"ja": ""}}, {ID: "hall", Type: domain.NodeTypeGoal, Labels: map[string]string{"ja": "ホール"}}},
			Edges: []domain.Edge{{ID: "e1", SourceNodeID: "gate", TargetNodeID: "hall", Direction: domain.EdgeDirectionOneWay}},
		},
	}, inlineTransactor{}, callerTenantEvents{})
	httpServer := httptest.NewServer(newTestHandler(t, keys, graphs))
	t.Cleanup(httpServer.Close)
	client := graphv1connect.NewGraphAuthoringServiceClient(connectrpc.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	req := &graphv1.PublishRevisionRequest{EventId: "fedcba9876543210"}
	ctx, info := connectrpc.NewClientContext(context.Background())
	info.RequestHeader().Set("Authorization", authorization)

	_, err := client.PublishRevision(ctx, req)
	if got, want := connectrpc.CodeOf(err), connectrpc.CodeFailedPrecondition; got != want {
		t.Fatalf("PublishRevision() error code = %v, want %v", got, want)
	}

	var connectErr *connectrpc.Error
	if !errors.As(err, &connectErr) || len(connectErr.Details()) != 1 {
		t.Fatalf("PublishRevision() error = %v, want one error detail", err)
	}

	got, detailErr := connectproto.UnmarshalErrorDetail(connectErr.Details()[0])
	if detailErr != nil {
		t.Fatalf("UnmarshalErrorDetail() error = %v", detailErr)
	}

	want := &graphv1.GraphViolations{Violations: []*graphv1.GraphViolation{{
		Kind:        graphv1.ViolationKind_VIOLATION_KIND_POINT_WITHOUT_LABEL,
		ElementKind: graphv1.ElementKind_ELEMENT_KIND_NODE,
		ElementId:   "gate",
	}}}
	if !proto.Equal(got, want) {
		t.Errorf("PublishRevision() error detail = %v, want %v", got, want)
	}
}

func TestMapObservationPoint(t *testing.T) {
	t.Parallel()

	authorization, keys := mintEventAccessJWT(t, "a1b2c3d4e5f60718", "fedcba9876543210")
	graphs := application.NewGraphService(draftGraphRepository{
		nopGraphRepository: nopGraphRepository{},
		draft: domain.GraphDocument{
			Nodes: []domain.Node{{ID: "gate", Type: domain.NodeTypeTransitOnly}, {ID: "hall", Type: domain.NodeTypeGoal}},
			Edges: []domain.Edge{{ID: "e1", SourceNodeID: "gate", TargetNodeID: "hall", Direction: domain.EdgeDirectionOneWay}},
		},
	}, inlineTransactor{}, callerTenantEvents{})
	httpServer := httptest.NewServer(newTestHandler(t, keys, graphs))
	t.Cleanup(httpServer.Close)
	client := graphv1connect.NewGraphAuthoringServiceClient(connectrpc.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	mapPoint := func(mapping *graphv1.ObservationPointMapping) (*graphv1.MapObservationPointResponse, error) {
		req := &graphv1.MapObservationPointRequest{EventId: "fedcba9876543210", Mapping: mapping}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		return client.MapObservationPoint(ctx, req)
	}

	t.Run("answers with the mapping onto a route", func(t *testing.T) {
		t.Parallel()

		mapping := &graphv1.ObservationPointMapping{
			ObservationPointId: "cam-1",
			Anchor:             &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_RouteId{RouteId: "e1"}, RoutePosition: proto.Float64(0.5)},
		}

		res, err := mapPoint(mapping)
		if err != nil {
			t.Fatalf("MapObservationPoint() error = %v", err)
		}

		if !proto.Equal(res.GetMapping(), mapping) {
			t.Errorf("MapObservationPoint() mapping = %v, want %v", res.GetMapping(), mapping)
		}

		if meta := res.GetMeta(); meta.GetEventId() != "fedcba9876543210" || len(meta.GetDraftRevisionId()) != 16 {
			t.Errorf("MapObservationPoint() meta = %v, want the event and its 16 character draft revision ID", meta)
		}
	})

	for _, tc := range []struct {
		name    string
		mapping *graphv1.ObservationPointMapping
		want    connectrpc.Code
	}{
		{"rejects a mapping without anchor", &graphv1.ObservationPointMapping{ObservationPointId: "cam-1"}, connectrpc.CodeInvalidArgument},
		{"rejects a missing mapping", nil, connectrpc.CodeInvalidArgument},
		{
			"rejects a point missing from the draft",
			&graphv1.ObservationPointMapping{ObservationPointId: "cam-1", Anchor: &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_PointId{PointId: "nowhere"}}},
			connectrpc.CodeFailedPrecondition,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := mapPoint(tc.mapping)
			if got := connectrpc.CodeOf(err); got != tc.want {
				t.Errorf("MapObservationPoint() error code = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUnmapObservationPoint(t *testing.T) {
	t.Parallel()

	graphs := application.NewGraphService(qrLocationRepository{
		draftGraphRepository: draftGraphRepository{
			nopGraphRepository: nopGraphRepository{},
			draft: domain.GraphDocument{
				Nodes: []domain.Node{{ID: "gate", Type: domain.NodeTypeTransitOnly}, {ID: "hall", Type: domain.NodeTypeGoal}},
				Edges: []domain.Edge{{ID: "e1", SourceNodeID: "gate", TargetNodeID: "hall", Direction: domain.EdgeDirectionOneWay}},
			},
		},
		placements: &domain.Placements{
			Mappings: []domain.ObservationPointMapping{{ObservationPointID: "cam-1", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindRoute, ElementID: "e1"}}},
		},
		published: &publishedPlacements{revisions: map[string]domain.Placements{}},
	}, inlineTransactor{}, callerTenantEvents{})
	authorization, keys := mintJWT(t, jwtgen.Config{
		TokenUse:       internaljwt.TokenUseEventAccess,
		TenantPublicID: "a1b2c3d4e5f60718",
		EventPublicID:  "fedcba9876543210",
		Scope:          "events.manage events.read",
	})
	httpServer := httptest.NewServer(newTestHandler(t, keys, graphs))
	t.Cleanup(httpServer.Close)
	client := graphv1connect.NewGraphAuthoringServiceClient(connectrpc.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	authorized := func() context.Context {
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		return ctx
	}
	unmap := func(observationPointID string) (*graphv1.UnmapObservationPointResponse, error) {
		return client.UnmapObservationPoint(authorized(), &graphv1.UnmapObservationPointRequest{EventId: "fedcba9876543210", ObservationPointId: observationPointID})
	}

	for _, observationPointID := range []string{"unknown", ""} {
		if _, err := unmap(observationPointID); connectrpc.CodeOf(err) != connectrpc.CodeNotFound {
			t.Errorf("UnmapObservationPoint(%q) error = %v, want code %v", observationPointID, err, connectrpc.CodeNotFound)
		}
	}

	unmapped, err := unmap("cam-1")
	if err != nil {
		t.Fatalf("UnmapObservationPoint() error = %v", err)
	}

	graph, err := client.GetGraph(authorized(), &graphv1.GetGraphRequest{EventId: "fedcba9876543210"})
	if err != nil {
		t.Fatalf("GetGraph() error = %v", err)
	}

	if len(graph.GetObservationPointMappings()) != 0 {
		t.Errorf("GetGraph() mappings = %v, want none", graph.GetObservationPointMappings())
	}

	if !proto.Equal(graph.GetMeta(), unmapped.GetMeta()) {
		t.Errorf("GetGraph() meta = %v, want the meta of the last edit %v", graph.GetMeta(), unmapped.GetMeta())
	}
}

type storedGraphRepository struct {
	nopGraphRepository

	saved      *domain.Graph
	placements domain.Placements
}

func (r storedGraphRepository) Save(_ context.Context, graph domain.Graph) error {
	*r.saved = graph

	return nil
}

func (r storedGraphRepository) FindByEventPublicID(context.Context, string, string) (domain.Graph, error) {
	if r.saved.EventPublicID() == "" {
		return domain.Graph{}, repository.ErrGraphNotFound
	}

	return domain.RestoreGraph(r.saved.TenantPublicID(), r.saved.EventPublicID(), r.saved.DraftParts(), r.placements, "")
}

func TestGetGraphRestoresTheSavedDocument(t *testing.T) {
	t.Parallel()

	var saved domain.Graph

	graphs := application.NewGraphService(storedGraphRepository{
		nopGraphRepository: nopGraphRepository{},
		saved:              &saved,
		placements: domain.Placements{
			Mappings: []domain.ObservationPointMapping{
				{ObservationPointID: "cam-1", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindRoute, ElementID: "to-hall", RoutePosition: proto.Float64(0.25)}},
			},
			QrLocations: []domain.QrLocation{
				{ID: "qr-1", Name: "Main gate", Kind: "entrance", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: "gate"}},
			},
		},
	}, inlineTransactor{}, callerTenantEvents{})
	authorization, keys := mintJWT(t, jwtgen.Config{
		TokenUse:       internaljwt.TokenUseEventAccess,
		TenantPublicID: "a1b2c3d4e5f60718",
		EventPublicID:  "fedcba9876543210",
		Scope:          "events.manage events.read",
	})
	httpServer := httptest.NewServer(newTestHandler(t, keys, graphs))
	t.Cleanup(httpServer.Close)
	client := graphv1connect.NewGraphAuthoringServiceClient(connectrpc.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	getGraph := func() (*graphv1.GetGraphResponse, error) {
		req := &graphv1.GetGraphRequest{EventId: "fedcba9876543210"}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		return client.GetGraph(ctx, req)
	}

	if _, err := getGraph(); connectrpc.CodeOf(err) != connectrpc.CodeNotFound {
		t.Fatalf("GetGraph() before any save error = %v, want code %v", err, connectrpc.CodeNotFound)
	}

	outer := &graphv1.NodeGroup{
		GroupId: "outer",
		Labels:  map[string]string{"ja": "会場"},
		Layout:  &graphv1.Layout{X: 0, Y: 0, Width: proto.Float64(800), Height: proto.Float64(600)},
	}
	inner := &graphv1.NodeGroup{
		GroupId:       "inner",
		Labels:        map[string]string{"ja": "ホール"},
		Layout:        &graphv1.Layout{X: 40, Y: 60},
		ParentGroupId: "outer",
		MinWidth:      proto.Float64(200),
		MinHeight:     proto.Float64(120),
	}
	outside := &graphv1.GraphNode{
		NodeId:   "outside",
		NodeType: graphv1.NodeType_NODE_TYPE_EXTERNAL,
		Labels:   map[string]string{"ja": "駅"},
		Layout:   &graphv1.Layout{X: -100, Y: 10},
	}
	gate := &graphv1.GraphNode{
		NodeId:   "gate",
		NodeType: graphv1.NodeType_NODE_TYPE_TRANSIT_ONLY,
		Labels:   map[string]string{"ja": "正門"},
		GroupId:  "outer",
		Layout:   &graphv1.Layout{X: 10, Y: 20, Width: proto.Float64(30), Height: proto.Float64(40)},
	}
	hall := &graphv1.GraphNode{
		NodeId:   "hall",
		NodeType: graphv1.NodeType_NODE_TYPE_GOAL_TRANSIT_MIXED,
		GroupId:  "inner",
		Layout:   &graphv1.Layout{X: 50, Y: 70},
	}
	fromOutside := &graphv1.GraphEdge{
		EdgeId:       "from-outside",
		SourceNodeId: "outside",
		TargetNodeId: "gate",
		Direction:    graphv1.EdgeDirection_EDGE_DIRECTION_ONE_WAY,
	}
	toHall := &graphv1.GraphEdge{
		EdgeId:       "to-hall",
		SourceNodeId: "gate",
		TargetNodeId: "hall",
		Direction:           graphv1.EdgeDirection_EDGE_DIRECTION_BOTH_WAYS,
		Label:               proto.String("通路"),
		DirectionChangeable: true,
		CapacityHint:        proto.Float64(42.5),
	}

	saveReq := &graphv1.SaveGraphRequest{
		EventId: "fedcba9876543210",
		Document: &graphv1.GraphDocument{
			Nodes:  []*graphv1.GraphNode{outside, hall, gate},
			Groups: []*graphv1.NodeGroup{outer, inner},
			Edges:  []*graphv1.GraphEdge{toHall, fromOutside},
			Gates:  []*graphv1.GateDesignation{{NodeId: "hall"}, {NodeId: "gate"}},
		},
	}
	ctx, info := connectrpc.NewClientContext(context.Background())
	info.RequestHeader().Set("Authorization", authorization)

	if _, err := client.SaveGraph(ctx, saveReq); err != nil {
		t.Fatalf("SaveGraph() error = %v", err)
	}

	placed, err := domain.RevisionID(saved.DocumentHash(), domain.Placements{
		Mappings: []domain.ObservationPointMapping{
			{ObservationPointID: "cam-1", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindRoute, ElementID: "to-hall", RoutePosition: proto.Float64(0.25)}},
		},
		QrLocations: []domain.QrLocation{
			{ID: "qr-1", Name: "Main gate", Kind: "entrance", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: "gate"}},
		},
	})
	if err != nil {
		t.Fatalf("RevisionID() error = %v", err)
	}

	res, err := getGraph()
	if err != nil {
		t.Fatalf("GetGraph() error = %v", err)
	}

	want := &graphv1.GetGraphResponse{
		Meta: &graphv1.GraphMeta{EventId: "fedcba9876543210", DraftRevisionId: placed},
		Document: &graphv1.GraphDocument{
			Nodes:  []*graphv1.GraphNode{gate, hall, outside},
			Groups: []*graphv1.NodeGroup{inner, outer},
			Edges:  []*graphv1.GraphEdge{fromOutside, toHall},
			Gates:  []*graphv1.GateDesignation{{NodeId: "gate"}, {NodeId: "hall"}},
		},
		ObservationPointMappings: []*graphv1.ObservationPointMapping{{
			ObservationPointId: "cam-1",
			Anchor:             &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_RouteId{RouteId: "to-hall"}, RoutePosition: proto.Float64(0.25)},
		}},
		QrLocations: []*graphv1.QrLocation{{
			QrLocationId: "qr-1",
			Name:         "Main gate",
			Kind:         "entrance",
			Anchor:       &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_PointId{PointId: "gate"}},
		}},
	}
	if !proto.Equal(res, want) {
		t.Errorf("GetGraph() = %v, want %v", res, want)
	}
}

type publishedGraphRepository struct {
	nopGraphRepository

	revision domain.PublishedRevision
	layout   domain.GraphLayout
}

func (r publishedGraphRepository) FindCurrentRevision(context.Context, string) (domain.PublishedRevision, error) {
	return r.revision, nil
}

func (r publishedGraphRepository) FindLayout(context.Context, domain.GraphRef) (domain.GraphLayout, error) {
	return r.layout, nil
}

func TestGetPublishedGraph(t *testing.T) {
	t.Parallel()

	published := domain.GraphDocument{
		Nodes: []domain.Node{
			{ID: "gate", Type: domain.NodeTypeTransitOnly, Labels: map[string]string{"ja": "正門"}},
			{ID: "hall", Type: domain.NodeTypeGoal, Labels: map[string]string{"ja": "ホール"}},
		},
		Edges: []domain.Edge{{ID: "to-hall", SourceNodeID: "gate", TargetNodeID: "hall", Direction: domain.EdgeDirectionBothWays}},
		Gates: []domain.GateDesignation{{NodeID: "gate"}},
	}.Parts()
	current := domain.GraphDocument{
		Nodes: []domain.Node{
			{ID: "gate", Type: domain.NodeTypeTransitOnly, Layout: domain.Layout{X: 10, Y: 20}},
			{ID: "hall", Type: domain.NodeTypeGoal, Layout: domain.Layout{X: 50, Y: 70}},
		},
	}.Parts().Layout

	authorization, keys := mintJWT(t, jwtgen.Config{
		TokenUse:       internaljwt.TokenUseEventAccess,
		TenantPublicID: "a1b2c3d4e5f60718",
		EventPublicID:  "fedcba9876543210",
		Scope:          "events.read",
	})

	getPublishedGraph := func(graphs repository.GraphRepository) (*graphv1.GetPublishedGraphResponse, error) {
		httpServer := httptest.NewServer(newTestHandler(t, keys, application.NewGraphService(graphs, inlineTransactor{}, callerTenantEvents{})))
		t.Cleanup(httpServer.Close)
		client := graphv1connect.NewGraphAuthoringServiceClient(connectrpc.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		return client.GetPublishedGraph(ctx, &graphv1.GetPublishedGraphRequest{EventId: "fedcba9876543210"})
	}

	t.Run("serves the current revision with the current layout to a reader of the event", func(t *testing.T) {
		t.Parallel()

		res, err := getPublishedGraph(publishedGraphRepository{
			nopGraphRepository: nopGraphRepository{},
			revision: domain.PublishedRevision{
				TenantPublicID: "a1b2c3d4e5f60718",
				EventPublicID:  "fedcba9876543210",
				RevisionID:     "0123456789abcdef",
				Kernel:         published.Kernel,
				Labels:         published.Labels,
			},
			layout: current,
		})
		if err != nil {
			t.Fatalf("GetPublishedGraph() error = %v", err)
		}

		want := &graphv1.GetPublishedGraphResponse{
			RevisionId: "0123456789abcdef",
			Document: &graphv1.GraphDocument{
				Nodes: []*graphv1.GraphNode{
					{NodeId: "gate", NodeType: graphv1.NodeType_NODE_TYPE_TRANSIT_ONLY, Labels: map[string]string{"ja": "正門"}, Layout: &graphv1.Layout{X: 10, Y: 20}},
					{NodeId: "hall", NodeType: graphv1.NodeType_NODE_TYPE_GOAL, Labels: map[string]string{"ja": "ホール"}, Layout: &graphv1.Layout{X: 50, Y: 70}},
				},
				Edges: []*graphv1.GraphEdge{{EdgeId: "to-hall", SourceNodeId: "gate", TargetNodeId: "hall", Direction: graphv1.EdgeDirection_EDGE_DIRECTION_BOTH_WAYS}},
				Gates: []*graphv1.GateDesignation{{NodeId: "gate"}},
			},
		}
		if !proto.Equal(res, want) {
			t.Errorf("GetPublishedGraph() = %v, want %v", res, want)
		}
	})

	t.Run("answers an event without a published revision with not found", func(t *testing.T) {
		t.Parallel()

		if _, err := getPublishedGraph(nopGraphRepository{}); connectrpc.CodeOf(err) != connectrpc.CodeNotFound {
			t.Errorf("GetPublishedGraph() error = %v, want code %v", err, connectrpc.CodeNotFound)
		}
	})
}

type qrLocationRepository struct {
	draftGraphRepository

	placements *domain.Placements
	published  *publishedPlacements
}

type publishedPlacements struct {
	draftRevisionID string
	revisionID      string
	revisions       map[string]domain.Placements
}

func (r qrLocationRepository) FindByEventPublicID(_ context.Context, tenantPublicID, eventPublicID string) (domain.Graph, error) {
	return domain.RestoreGraph(tenantPublicID, eventPublicID, r.draft.Parts(), *r.placements, r.published.revisionID)
}

func (r qrLocationRepository) FindDraftKernelForUpdate(ctx context.Context, tenantPublicID, eventPublicID string) (domain.DraftKernel, error) {
	draft, err := r.draftGraphRepository.FindDraftKernelForUpdate(ctx, tenantPublicID, eventPublicID)
	draft.RevisionID = r.published.revisionID

	return draft, err
}

func (r qrLocationRepository) FindPlacements(context.Context, domain.GraphRef) (domain.Placements, error) {
	return domain.Placements{Mappings: slices.Clone(r.placements.Mappings), QrLocations: slices.Clone(r.placements.QrLocations)}, nil
}

func (r qrLocationRepository) SaveDraftRevisionID(_ context.Context, _ domain.GraphRef, revisionID string) error {
	r.published.draftRevisionID = revisionID

	return nil
}

func (r qrLocationRepository) FindDraftRevisionForUpdate(ctx context.Context, tenantPublicID, eventPublicID string) (domain.DraftRevision, error) {
	draft, err := r.draftGraphRepository.FindDraftRevisionForUpdate(ctx, tenantPublicID, eventPublicID)
	draft.RevisionID = r.published.draftRevisionID

	return draft, err
}

func (r qrLocationRepository) Publish(_ context.Context, _ domain.GraphRef, placements domain.Placements) error {
	r.published.revisions[r.published.draftRevisionID] = placements
	r.published.revisionID = r.published.draftRevisionID

	return nil
}

func (r qrLocationRepository) FindRevision(_ context.Context, eventPublicID, revisionID string) (domain.PublishedRevision, error) {
	placements, ok := r.published.revisions[revisionID]
	if !ok {
		return domain.PublishedRevision{}, repository.ErrRevisionNotFound
	}

	return domain.PublishedRevision{TenantPublicID: "a1b2c3d4e5f60718", EventPublicID: eventPublicID, RevisionID: revisionID, Placements: placements}, nil
}

func (r qrLocationRepository) RemoveObservationPointMapping(_ context.Context, _ domain.GraphRef, observationPointID string) error {
	i := slices.IndexFunc(r.placements.Mappings, func(stored domain.ObservationPointMapping) bool {
		return stored.ObservationPointID == observationPointID
	})
	if i < 0 {
		return repository.ErrObservationPointMappingNotFound
	}

	r.placements.Mappings = slices.Delete(r.placements.Mappings, i, i+1)

	return nil
}

func (r qrLocationRepository) AddQrLocation(_ context.Context, _ domain.GraphRef, location domain.QrLocation) error {
	r.placements.QrLocations = append(r.placements.QrLocations, location)

	return nil
}

func (r qrLocationRepository) UpdateQrLocation(_ context.Context, _ domain.GraphRef, location domain.QrLocation) error {
	i := slices.IndexFunc(r.placements.QrLocations, func(stored domain.QrLocation) bool { return stored.ID == location.ID })
	if i < 0 {
		return repository.ErrQrLocationNotFound
	}

	r.placements.QrLocations[i] = location

	return nil
}

func (r qrLocationRepository) RemoveQrLocation(_ context.Context, _ domain.GraphRef, qrLocationID string) error {
	i := slices.IndexFunc(r.placements.QrLocations, func(stored domain.QrLocation) bool { return stored.ID == qrLocationID })
	if i < 0 {
		return repository.ErrQrLocationNotFound
	}

	r.placements.QrLocations = slices.Delete(r.placements.QrLocations, i, i+1)

	return nil
}

func TestQrLocations(t *testing.T) {
	t.Parallel()

	graphs := application.NewGraphService(qrLocationRepository{
		draftGraphRepository: draftGraphRepository{
			nopGraphRepository: nopGraphRepository{},
			draft: domain.GraphDocument{
				Nodes: []domain.Node{{ID: "gate", Type: domain.NodeTypeTransitOnly, Labels: map[string]string{"ja": "入口"}}, {ID: "hall", Type: domain.NodeTypeGoal, Labels: map[string]string{"ja": "ホール"}}},
				Edges: []domain.Edge{{ID: "e1", SourceNodeID: "gate", TargetNodeID: "hall", Direction: domain.EdgeDirectionOneWay}},
			},
		},
		placements: &domain.Placements{
			Mappings: []domain.ObservationPointMapping{{ObservationPointID: "cam-1", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindRoute, ElementID: "e1"}}},
		},
		published: &publishedPlacements{revisions: map[string]domain.Placements{}},
	}, inlineTransactor{}, callerTenantEvents{})

	authorization, keys := mintJWT(t, jwtgen.Config{
		TokenUse:       internaljwt.TokenUseEventAccess,
		TenantPublicID: "a1b2c3d4e5f60718",
		EventPublicID:  "fedcba9876543210",
		Scope:          "events.manage events.read",
	})
	httpServer := httptest.NewServer(newTestHandler(t, keys, graphs))
	t.Cleanup(httpServer.Close)
	client := graphv1connect.NewGraphAuthoringServiceClient(connectrpc.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	serviceAuthorization, serviceKeys := mintInternalJWT(t, internaljwt.TokenUseService, "", "")
	supplyClient := newSupplyClient(t, serviceKeys, graphs)

	addQrLocation := func(location *graphv1.QrLocation) (*graphv1.AddQrLocationResponse, error) {
		req := &graphv1.AddQrLocationRequest{EventId: "fedcba9876543210", QrLocation: location}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		return client.AddQrLocation(ctx, req)
	}
	updateQrLocation := func(location *graphv1.QrLocation) (*graphv1.UpdateQrLocationResponse, error) {
		req := &graphv1.UpdateQrLocationRequest{EventId: "fedcba9876543210", QrLocation: location}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		return client.UpdateQrLocation(ctx, req)
	}
	removeQrLocation := func(qrLocationID string) (*graphv1.RemoveQrLocationResponse, error) {
		req := &graphv1.RemoveQrLocationRequest{EventId: "fedcba9876543210", QrLocationId: qrLocationID}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		return client.RemoveQrLocation(ctx, req)
	}
	publish := func() string {
		t.Helper()

		req := &graphv1.PublishRevisionRequest{EventId: "fedcba9876543210"}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		res, err := client.PublishRevision(ctx, req)
		if err != nil {
			t.Fatalf("PublishRevision() error = %v", err)
		}

		return res.GetRevisionId()
	}
	getQrLocationsOf := func(tenantID, revisionID string) (*graphv1.GetQrLocationsResponse, error) {
		req := &graphv1.GetQrLocationsRequest{EventId: "fedcba9876543210", RevisionId: revisionID, TenantId: tenantID}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", serviceAuthorization)

		return supplyClient.GetQrLocations(ctx, req)
	}
	getQrLocations := func(revisionID string) (*graphv1.GetQrLocationsResponse, error) {
		return getQrLocationsOf("a1b2c3d4e5f60718", revisionID)
	}
	getGraph := func() *graphv1.GetGraphResponse {
		t.Helper()

		req := &graphv1.GetGraphRequest{EventId: "fedcba9876543210"}
		ctx, info := connectrpc.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", authorization)

		res, err := client.GetGraph(ctx, req)
		if err != nil {
			t.Fatalf("GetGraph() error = %v", err)
		}

		return res
	}
	equalLocations := func(got, want []*graphv1.QrLocation) bool {
		return slices.EqualFunc(got, want, func(a, b *graphv1.QrLocation) bool { return proto.Equal(a, b) })
	}
	assertDraft := func(meta *graphv1.GraphMeta, want ...*graphv1.QrLocation) {
		t.Helper()

		graph := getGraph()
		if !equalLocations(graph.GetQrLocations(), want) {
			t.Errorf("GetGraph() QR locations = %v, want %v", graph.GetQrLocations(), want)
		}

		if !proto.Equal(graph.GetMeta(), meta) {
			t.Errorf("GetGraph() meta = %v, want the meta of the last edit %v", graph.GetMeta(), meta)
		}
	}
	assertPublished := func(revisionID string, want ...*graphv1.QrLocation) {
		t.Helper()

		res, err := getQrLocations(revisionID)
		if err != nil {
			t.Fatalf("GetQrLocations(%q) error = %v", revisionID, err)
		}

		if !equalLocations(res.GetQrLocations(), want) || res.GetRevisionId() != revisionID {
			t.Errorf("GetQrLocations(%q) = %v, want revision %q with %v", revisionID, res, revisionID, want)
		}
	}

	initial := getGraph().GetMeta()

	added, err := addQrLocation(&graphv1.QrLocation{
		Name:   "Main gate",
		Kind:   "entrance",
		Anchor: &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_PointId{PointId: "gate"}},
	})
	if err != nil {
		t.Fatalf("AddQrLocation() error = %v", err)
	}

	location := added.GetQrLocation()
	if location.GetQrLocationId() == "" {
		t.Fatalf("AddQrLocation() = %v, want an assigned qr_location_id", added)
	}

	if added.GetMeta().GetDraftRevisionId() == initial.GetDraftRevisionId() {
		t.Errorf("AddQrLocation() draft revision = %q, want it to differ from %q", added.GetMeta().GetDraftRevisionId(), initial.GetDraftRevisionId())
	}

	assertDraft(added.GetMeta(), location)

	if _, err := getQrLocations(added.GetMeta().GetDraftRevisionId()); connectrpc.CodeOf(err) != connectrpc.CodeNotFound {
		t.Errorf("GetQrLocations() of the unpublished draft error = %v, want code %v", err, connectrpc.CodeNotFound)
	}

	first := publish()
	if first != added.GetMeta().GetDraftRevisionId() {
		t.Errorf("PublishRevision() revision = %q, want the draft revision %q", first, added.GetMeta().GetDraftRevisionId())
	}

	assertPublished(first, location)

	moved := &graphv1.QrLocation{
		QrLocationId: location.GetQrLocationId(),
		Name:         "Hall door",
		Kind:         "entrance",
		Anchor:       &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_PointId{PointId: "hall"}},
	}

	updated, err := updateQrLocation(moved)
	if err != nil {
		t.Fatalf("UpdateQrLocation() error = %v", err)
	}

	if !proto.Equal(updated.GetQrLocation(), moved) {
		t.Errorf("UpdateQrLocation() = %v, want %v", updated.GetQrLocation(), moved)
	}

	if meta := updated.GetMeta(); meta.GetRevisionId() != first || meta.GetDraftRevisionId() == first {
		t.Errorf("UpdateQrLocation() meta = %v, want published revision %q and a new draft revision", meta, first)
	}

	assertDraft(updated.GetMeta(), moved)
	assertPublished(first, location)

	second := publish()
	assertPublished(second, moved)
	assertPublished(first, location)

	if _, err := getQrLocationsOf("", second); connectrpc.CodeOf(err) != connectrpc.CodeInvalidArgument {
		t.Errorf("GetQrLocations(%q) without tenant_id error = %v, want invalid_argument", second, err)
	}

	removed, err := removeQrLocation(location.GetQrLocationId())
	if err != nil {
		t.Fatalf("RemoveQrLocation() error = %v", err)
	}

	if removed.GetMeta().GetDraftRevisionId() != initial.GetDraftRevisionId() {
		t.Errorf("RemoveQrLocation() draft revision = %q, want the revision before the QR location was added %q",
			removed.GetMeta().GetDraftRevisionId(), initial.GetDraftRevisionId())
	}

	assertDraft(removed.GetMeta())
	assertPublished(second, moved)

	onGate := &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_PointId{PointId: "gate"}}

	for _, tc := range []struct {
		name string
		call func() error
		want connectrpc.Code
	}{
		{
			"rejects a missing QR location",
			func() error {
				_, err := addQrLocation(nil)

				return err
			},
			connectrpc.CodeInvalidArgument,
		},
		{
			"rejects a QR location without kind",
			func() error {
				_, err := addQrLocation(&graphv1.QrLocation{Name: "Main gate", Anchor: onGate})

				return err
			},
			connectrpc.CodeInvalidArgument,
		},
		{
			"rejects a point missing from the draft",
			func() error {
				_, err := addQrLocation(&graphv1.QrLocation{
					Name: "Nowhere", Kind: "poster", Anchor: &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_PointId{PointId: "nowhere"}},
				})

				return err
			},
			connectrpc.CodeFailedPrecondition,
		},
		{
			"rejects a route mapped to a camera",
			func() error {
				_, err := addQrLocation(&graphv1.QrLocation{
					Name: "Corridor", Kind: "poster", Anchor: &kernelv1.GraphAnchor{Target: &kernelv1.GraphAnchor_RouteId{RouteId: "e1"}},
				})

				return err
			},
			connectrpc.CodeFailedPrecondition,
		},
		{
			"rejects updating an unknown QR location",
			func() error {
				_, err := updateQrLocation(&graphv1.QrLocation{QrLocationId: "unknown", Name: "Main gate", Kind: "entrance", Anchor: onGate})

				return err
			},
			connectrpc.CodeNotFound,
		},
		{
			"rejects removing an unknown QR location",
			func() error {
				_, err := removeQrLocation("unknown")

				return err
			},
			connectrpc.CodeNotFound,
		},
		{
			"rejects reading QR locations without a revision ID",
			func() error {
				_, err := getQrLocations("")

				return err
			},
			connectrpc.CodeInvalidArgument,
		},
		{
			"rejects reading QR locations of another tenant",
			func() error {
				_, err := getQrLocationsOf("ffffffffffffffff", second)

				return err
			},
			connectrpc.CodePermissionDenied,
		},
	} {
		if got := connectrpc.CodeOf(tc.call()); got != tc.want {
			t.Errorf("%s: error code = %v, want %v", tc.name, got, tc.want)
		}
	}

	assertDraft(removed.GetMeta())
}
