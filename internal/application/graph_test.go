//go:generate go tool mockgen -source=../repository/graph.go -destination=mock_graph_repository_test.go -package=application_test

package application_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"regexp"
	"testing"

	internaljwt "github.com/pj-hoakari/internal-jwt-handling"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/application"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/domain"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/repository"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/tenantctx"
	"go.uber.org/mock/gomock"
)

const (
	tenantID = "a1b2c3d4e5f60718"
	eventID  = "fedcba9876543210"
)

var revisionIDPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

type transactionKey struct{}

type fakeTransactor struct {
	commitErr error
}

func (f fakeTransactor) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	if err := fn(context.WithValue(ctx, transactionKey{}, true)); err != nil {
		return err
	}

	return f.commitErr
}

var inTransaction = gomock.Cond(func(ctx context.Context) bool { return ctx.Value(transactionKey{}) != nil })

func eventContext(tenantPublicID, eventPublicID string) context.Context {
	return internaljwt.ContextWithClaims(context.Background(), internaljwt.Claims{
		TokenUse:       internaljwt.TokenUseEventAccess,
		TenantPublicID: tenantPublicID,
		EventPublicID:  eventPublicID,
	})
}

func document(nodeID string) *domain.GraphDocument {
	return &domain.GraphDocument{
		Nodes: []domain.Node{{ID: nodeID, Type: domain.NodeTypeGoal}, {ID: nodeID + "-peer", Type: domain.NodeTypeGoal}},
		Edges: []domain.Edge{{ID: nodeID + "-route", SourceNodeID: nodeID, TargetNodeID: nodeID + "-peer", Direction: domain.EdgeDirectionBothWays}},
	}
}

func newGraph(t *testing.T, tenantPublicID string, draft *domain.GraphDocument) domain.Graph {
	t.Helper()

	graph, err := domain.NewGraph(tenantPublicID, eventID, *draft)
	if err != nil {
		t.Fatalf("NewGraph() error = %v", err)
	}

	return graph
}

func draftKernel(t *testing.T, tenantPublicID string, draft *domain.GraphDocument) domain.DraftKernel {
	t.Helper()

	graph := newGraph(t, tenantPublicID, draft)

	return domain.DraftKernel{GraphRef: graph.Ref(), Kernel: graph.DraftParts().Kernel, DocumentHash: graph.DocumentHash(), RevisionID: "0123456789abcdef"}
}

func restoreGraph(t *testing.T, draft *domain.GraphDocument, placements domain.Placements) domain.Graph {
	t.Helper()

	graph, err := domain.RestoreGraph(tenantID, eventID, draft.Parts(), placements, "")
	if err != nil {
		t.Fatalf("RestoreGraph() error = %v", err)
	}

	return graph
}

func expectDraftRevisionIDSaved(t *testing.T, graphs *MockGraphRepository, draft domain.DraftKernel, edited domain.Placements) (domain.GraphMeta, []any) {
	t.Helper()

	draftRevisionID, err := domain.RevisionID(draft.DocumentHash, edited)
	if err != nil {
		t.Fatalf("RevisionID() error = %v", err)
	}

	return domain.GraphMeta{EventPublicID: eventID, RevisionID: draft.RevisionID, DraftRevisionID: draftRevisionID}, []any{
		graphs.EXPECT().FindPlacements(inTransaction, draft.GraphRef).Return(edited, nil),
		graphs.EXPECT().SaveDraftRevisionID(inTransaction, draft.GraphRef, draftRevisionID).Return(nil),
	}
}

func saveNewGraph(t *testing.T, draft *domain.GraphDocument) domain.Graph {
	t.Helper()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(domain.Graph{}, repository.ErrGraphNotFound)
	graphs.EXPECT().Save(inTransaction, gomock.Any()).Return(nil)

	graph, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
		EventPublicID: eventID,
		Document:      draft,
	})
	if err != nil {
		t.Fatalf("SaveGraph() error = %v", err)
	}

	return graph
}

func TestSaveGraphDerivesDraftRevisionIDFromDocument(t *testing.T) {
	t.Parallel()

	first := saveNewGraph(t, document("n1")).DraftRevisionID()
	if !revisionIDPattern.MatchString(first) {
		t.Errorf("DraftRevisionID() = %q, want 16 lowercase hex characters", first)
	}

	if again := saveNewGraph(t, document("n1")).DraftRevisionID(); again != first {
		t.Errorf("DraftRevisionID() for the same document = %q, want %q", again, first)
	}

	if other := saveNewGraph(t, document("n2")).DraftRevisionID(); other == first {
		t.Errorf("DraftRevisionID() for a different document = %q, want it to differ from %q", other, first)
	}
}

func TestSaveGraphKeepsDraftRevisionIDWhenResavingSameDocument(t *testing.T) {
	t.Parallel()

	existing := newGraph(t, tenantID, document("n1"))

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(existing, nil)
	graphs.EXPECT().Save(inTransaction, gomock.Any()).Return(nil)

	graph, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
		EventPublicID: eventID,
		Document:      document("n1"),
	})
	if err != nil {
		t.Fatalf("SaveGraph() error = %v", err)
	}

	if graph.DraftRevisionID() != existing.DraftRevisionID() {
		t.Errorf("DraftRevisionID() = %q, want the existing %q", graph.DraftRevisionID(), existing.DraftRevisionID())
	}
}

func TestSaveGraphRejectsUnencodableLayoutWithoutSaving(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(domain.Graph{}, repository.ErrGraphNotFound)

	draft := document("n1")
	draft.Nodes[0].Layout.X = math.NaN()

	_, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
		EventPublicID: eventID,
		Document:      draft,
	})
	if !errors.Is(err, domain.ErrInvalidGraphDocument) {
		t.Errorf("SaveGraph() error = %v, want %v", err, domain.ErrInvalidGraphDocument)
	}
}

func TestSaveGraphCreatesGraphOnFirstSave(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	graphs := NewMockGraphRepository(ctrl)
	graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(domain.Graph{}, repository.ErrGraphNotFound)

	var saved domain.Graph

	graphs.EXPECT().Save(inTransaction, gomock.Any()).DoAndReturn(func(_ context.Context, graph domain.Graph) error {
		saved = graph

		return nil
	})

	graph, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
		EventPublicID: eventID,
		Document:      document("n1"),
	})
	if err != nil {
		t.Fatalf("SaveGraph() error = %v", err)
	}

	if saved.TenantPublicID() != tenantID || saved.EventPublicID() != eventID || saved.Draft().Nodes[0].ID != "n1" {
		t.Errorf("saved graph = %+v, want a new graph for tenant %s event %s holding the document", saved, tenantID, eventID)
	}

	if !revisionIDPattern.MatchString(saved.DraftRevisionID()) {
		t.Errorf("DraftRevisionID() = %q, want 16 hex characters", saved.DraftRevisionID())
	}

	if saved.RevisionID() != "" {
		t.Errorf("RevisionID() = %q, want empty before publishing", saved.RevisionID())
	}

	if graph.DraftRevisionID() != saved.DraftRevisionID() {
		t.Errorf("returned DraftRevisionID() = %q, want the saved %q", graph.DraftRevisionID(), saved.DraftRevisionID())
	}
}

func TestSaveGraphReplacesDraftOfExistingGraph(t *testing.T) {
	t.Parallel()

	existing := newGraph(t, tenantID, document("old"))

	ctrl := gomock.NewController(t)
	graphs := NewMockGraphRepository(ctrl)
	graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(existing, nil)

	var saved domain.Graph

	graphs.EXPECT().Save(inTransaction, gomock.Any()).DoAndReturn(func(_ context.Context, graph domain.Graph) error {
		saved = graph

		return nil
	})

	_, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
		EventPublicID: eventID,
		Document:      document("new"),
	})
	if err != nil {
		t.Fatalf("SaveGraph() error = %v", err)
	}

	if saved.TenantPublicID() != tenantID || saved.EventPublicID() != eventID {
		t.Errorf("saved graph owner = %s/%s, want %s/%s", saved.TenantPublicID(), saved.EventPublicID(), tenantID, eventID)
	}

	if got := saved.Draft().Nodes[0].ID; got != "new" {
		t.Errorf("saved draft node = %q, want %q", got, "new")
	}

	if id := saved.DraftRevisionID(); id == existing.DraftRevisionID() || !revisionIDPattern.MatchString(id) {
		t.Errorf("DraftRevisionID() = %q, want a 16 hex character ID that differs from the old draft's", id)
	}
}

func TestSaveGraphRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input application.SaveGraphInput
		want  error
	}{
		{"missing event ID", application.SaveGraphInput{EventPublicID: "", Document: document("n1")}, application.ErrEventIDRequired},
		{"missing document", application.SaveGraphInput{EventPublicID: eventID, Document: nil}, application.ErrGraphDocumentRequired},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			service := application.NewGraphService(NewMockGraphRepository(gomock.NewController(t)), fakeTransactor{}, activeEvent)

			_, err := service.SaveGraph(eventContext(tenantID, eventID), tt.input)
			if !errors.Is(err, tt.want) {
				t.Errorf("SaveGraph() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSaveGraphRejectsUnauthorizedContext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"other event", eventContext(tenantID, "0123456789abcdef"), tenantctx.ErrEventMismatch},
		{"no event claim", eventContext(tenantID, ""), tenantctx.ErrEventMissing},
		{"no tenant claim", eventContext("", eventID), tenantctx.ErrMissing},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			service := application.NewGraphService(NewMockGraphRepository(gomock.NewController(t)), fakeTransactor{}, activeEvent)

			_, err := service.SaveGraph(tt.ctx, application.SaveGraphInput{EventPublicID: eventID, Document: document("n1")})
			if !errors.Is(err, tt.want) {
				t.Errorf("SaveGraph() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSaveGraphRejectsGraphOfAnotherTenant(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	graphs := NewMockGraphRepository(ctrl)
	graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).
		Return(newGraph(t, "ffffffffffffffff", document("old")), nil)

	_, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
		EventPublicID: eventID,
		Document:      document("new"),
	})
	if !errors.Is(err, tenantctx.ErrMismatch) {
		t.Errorf("SaveGraph() error = %v, want %v", err, tenantctx.ErrMismatch)
	}
}

func TestSaveGraphPropagatesRepositoryErrors(t *testing.T) {
	t.Parallel()

	errStore := errors.New("store unavailable")

	t.Run("find", func(t *testing.T) {
		t.Parallel()

		graphs := NewMockGraphRepository(gomock.NewController(t))
		graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(domain.Graph{}, errStore)

		_, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{EventPublicID: eventID, Document: document("n1")})
		if !errors.Is(err, errStore) {
			t.Errorf("SaveGraph() error = %v, want %v", err, errStore)
		}
	})

	t.Run("save", func(t *testing.T) {
		t.Parallel()

		graphs := NewMockGraphRepository(gomock.NewController(t))
		graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(domain.Graph{}, repository.ErrGraphNotFound)
		graphs.EXPECT().Save(inTransaction, gomock.Any()).Return(errStore)

		_, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{EventPublicID: eventID, Document: document("n1")})
		if !errors.Is(err, errStore) {
			t.Errorf("SaveGraph() error = %v, want %v", err, errStore)
		}
	})
}

func TestSaveGraphReadsForUpdateThenSavesInOneTransaction(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	gomock.InOrder(
		graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(domain.Graph{}, repository.ErrGraphNotFound),
		graphs.EXPECT().Save(inTransaction, gomock.Any()).Return(nil),
	)

	if _, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
		EventPublicID: eventID,
		Document:      document("n1"),
	}); err != nil {
		t.Fatalf("SaveGraph() error = %v", err)
	}
}

func TestSaveGraphFailsWhenTransactionDoesNotCommit(t *testing.T) {
	t.Parallel()

	errCommit := errors.New("commit failed")

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(domain.Graph{}, repository.ErrGraphNotFound)
	graphs.EXPECT().Save(inTransaction, gomock.Any()).Return(nil)

	graph, err := application.NewGraphService(graphs, fakeTransactor{commitErr: errCommit}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
		EventPublicID: eventID,
		Document:      document("n1"),
	})
	if !errors.Is(err, errCommit) {
		t.Errorf("SaveGraph() error = %v, want %v", err, errCommit)
	}

	if graph.DraftRevisionID() != "" {
		t.Errorf("SaveGraph() returned DraftRevisionID() = %q for an uncommitted save, want empty", graph.DraftRevisionID())
	}
}

func publish(ctx context.Context, graphs repository.GraphRepository) (domain.DraftRevision, error) {
	return application.NewGraphService(graphs, fakeTransactor{}, activeEvent).PublishRevision(ctx, application.PublishRevisionInput{EventPublicID: eventID})
}

func TestPublishRevisionPublishesDraftWithItsPlacementsUnderLockInOneTransaction(t *testing.T) {
	t.Parallel()

	draft := publishableDraft()
	placements := domain.Placements{Mappings: []domain.ObservationPointMapping{pointMapping("n1")}, QrLocations: []domain.QrLocation{qrLocation("n1-peer")}}

	graphs := NewMockGraphRepository(gomock.NewController(t))
	gomock.InOrder(
		graphs.EXPECT().FindDraftRevisionForUpdate(inTransaction, tenantID, eventID).Return(draft, nil),
		graphs.EXPECT().FindPlacements(inTransaction, draft.GraphRef).Return(placements, nil),
		graphs.EXPECT().Publish(inTransaction, draft.GraphRef, placements).Return(nil),
	)

	got, err := publish(eventContext(tenantID, eventID), graphs)
	if err != nil {
		t.Fatalf("PublishRevision() error = %v", err)
	}

	if !reflect.DeepEqual(got, draft) {
		t.Errorf("PublishRevision() = %+v, want %+v", got, draft)
	}
}

func publishableDraft() domain.DraftRevision {
	return domain.DraftRevision{
		GraphRef:   domain.GraphRef{TenantPublicID: tenantID, EventPublicID: eventID},
		RevisionID: "0123456789abcdef",
		Kernel: domain.GraphKernel{
			Points: []domain.Point{{ID: "n1", Type: domain.PointTypeGoal}, {ID: "n1-peer", Type: domain.PointTypeGoal}},
			Routes: []domain.Route{{ID: "n1-route", FromPointID: "n1", ToPointID: "n1-peer", Direction: domain.DirectionAttributeBothWays}},
		},
		Labels: domain.GraphLabels{Points: map[string]map[string]string{"n1": {"ja": "入口"}, "n1-peer": {"en": "Hall"}}},
	}
}

func TestPublishRevisionRejectsUnpublishableDraftWithoutPublishing(t *testing.T) {
	t.Parallel()

	draft := publishableDraft()
	draft.Labels.Points["n1-peer"] = map[string]string{"ja": ""}

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindDraftRevisionForUpdate(inTransaction, tenantID, eventID).Return(draft, nil)

	_, err := publish(eventContext(tenantID, eventID), graphs)

	var unpublishable domain.UnpublishableGraph
	if !errors.As(err, &unpublishable) {
		t.Fatalf("PublishRevision() error = %v, want domain.UnpublishableGraph", err)
	}

	if got := unpublishable.Violations; len(got) != 1 || got[0].Kind != domain.ViolationKindPointWithoutLabel || got[0].ElementID != "n1-peer" {
		t.Errorf("PublishRevision() violations = %+v, want n1-peer without a display name", got)
	}
}

func TestPublishRevisionAppliesConfiguredGraphSizeLimit(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindDraftRevisionForUpdate(inTransaction, tenantID, eventID).Return(publishableDraft(), nil)

	service := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).WithGraphSizeLimit(domain.GraphSizeLimit{Points: 1, Routes: 100})

	_, err := service.PublishRevision(eventContext(tenantID, eventID), application.PublishRevisionInput{EventPublicID: eventID})

	var unpublishable domain.UnpublishableGraph
	if !errors.As(err, &unpublishable) {
		t.Fatalf("PublishRevision() error = %v, want domain.UnpublishableGraph", err)
	}

	if got := unpublishable.Violations; len(got) != 1 || got[0].Kind != domain.ViolationKindTooManyPoints {
		t.Errorf("PublishRevision() violations = %+v, want too many points", got)
	}
}

func TestPublishRevisionWithoutDraftPublishesNothing(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindDraftRevisionForUpdate(inTransaction, tenantID, eventID).Return(domain.DraftRevision{}, repository.ErrGraphNotFound)

	if _, err := publish(eventContext(tenantID, eventID), graphs); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("PublishRevision() error = %v, want %v", err, repository.ErrGraphNotFound)
	}
}

func TestPublishRevisionRejectsGraphOfAnotherTenant(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindDraftRevisionForUpdate(inTransaction, tenantID, eventID).Return(domain.DraftRevision{GraphRef: domain.GraphRef{TenantPublicID: "ffffffffffffffff", EventPublicID: eventID}}, nil)

	if _, err := publish(eventContext(tenantID, eventID), graphs); !errors.Is(err, tenantctx.ErrMismatch) {
		t.Errorf("PublishRevision() error = %v, want %v", err, tenantctx.ErrMismatch)
	}
}

func TestPublishRevisionRejectsUnauthorizedContext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		ctx   context.Context
		input application.PublishRevisionInput
		want  error
	}{
		{"missing event ID", eventContext(tenantID, eventID), application.PublishRevisionInput{EventPublicID: ""}, application.ErrEventIDRequired},
		{"other event", eventContext(tenantID, "0123456789abcdef"), application.PublishRevisionInput{EventPublicID: eventID}, tenantctx.ErrEventMismatch},
		{"no tenant claim", eventContext("", eventID), application.PublishRevisionInput{EventPublicID: eventID}, tenantctx.ErrMissing},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			service := application.NewGraphService(NewMockGraphRepository(gomock.NewController(t)), fakeTransactor{}, activeEvent)

			if _, err := service.PublishRevision(tt.ctx, tt.input); !errors.Is(err, tt.want) {
				t.Errorf("PublishRevision() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func getGraph(ctx context.Context, graphs repository.GraphRepository) (domain.Graph, error) {
	archivedEvent := fakeEvents{eventID: domain.NewEvent(eventID, tenantID, true)}

	return application.NewGraphService(graphs, fakeTransactor{}, archivedEvent).GetGraph(ctx, application.GetGraphInput{EventPublicID: eventID})
}

func TestGetGraphServesDraftAndPlacementsOfArchivedEvent(t *testing.T) {
	t.Parallel()

	draft := restoreGraph(t, document("n1"), domain.Placements{
		Mappings:    []domain.ObservationPointMapping{{ObservationPointID: "cam-1", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: "n1"}}},
		QrLocations: []domain.QrLocation{{ID: "qr-1", Name: "Gate", Kind: "entrance", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: "n1"}}},
	})

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindByEventPublicID(gomock.Any(), tenantID, eventID).Return(draft, nil)

	got, err := getGraph(eventContext(tenantID, eventID), graphs)
	if err != nil {
		t.Fatalf("GetGraph() error = %v", err)
	}

	if !reflect.DeepEqual(got, draft) {
		t.Errorf("GetGraph() = %#v, want %#v", got, draft)
	}
}

func TestGetGraphWithoutSavedGraphReportsNotFound(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindByEventPublicID(gomock.Any(), tenantID, eventID).Return(domain.Graph{}, repository.ErrGraphNotFound)

	if _, err := getGraph(eventContext(tenantID, eventID), graphs); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("GetGraph() error = %v, want %v", err, repository.ErrGraphNotFound)
	}
}

func TestGetGraphRejectsGraphOfAnotherTenant(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindByEventPublicID(gomock.Any(), tenantID, eventID).Return(newGraph(t, "ffffffffffffffff", document("n1")), nil)

	if _, err := getGraph(eventContext(tenantID, eventID), graphs); !errors.Is(err, tenantctx.ErrMismatch) {
		t.Errorf("GetGraph() error = %v, want %v", err, tenantctx.ErrMismatch)
	}
}

func TestGetGraphRejectsUnauthorizedContext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		ctx   context.Context
		input application.GetGraphInput
		want  error
	}{
		{"missing event ID", eventContext(tenantID, eventID), application.GetGraphInput{EventPublicID: ""}, application.ErrEventIDRequired},
		{"other event", eventContext(tenantID, "0123456789abcdef"), application.GetGraphInput{EventPublicID: eventID}, tenantctx.ErrEventMismatch},
		{"no tenant claim", eventContext("", eventID), application.GetGraphInput{EventPublicID: eventID}, tenantctx.ErrMissing},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			service := application.NewGraphService(NewMockGraphRepository(gomock.NewController(t)), fakeTransactor{}, unconsultedEvents{t})

			if _, err := service.GetGraph(tt.ctx, tt.input); !errors.Is(err, tt.want) {
				t.Errorf("GetGraph() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func serviceContext(tenantPublicID, eventPublicID string) context.Context {
	return internaljwt.ContextWithClaims(context.Background(), internaljwt.Claims{
		TokenUse:       internaljwt.TokenUseService,
		TenantPublicID: tenantPublicID,
		EventPublicID:  eventPublicID,
	})
}

func publishedRevision(tenantPublicID string) domain.PublishedRevision {
	return domain.PublishedRevision{
		TenantPublicID: tenantPublicID,
		EventPublicID:  eventID,
		RevisionID:     "0123456789abcdef",
		Kernel:         document("n1").Parts().Kernel,
		Placements: domain.Placements{
			Mappings:    []domain.ObservationPointMapping{pointMapping("n1")},
			QrLocations: []domain.QrLocation{{ID: "qr-1", Name: "Entrance poster", Kind: "poster", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: "n1-peer"}}},
		},
	}
}

func TestGetCurrentRevisionServesKernelGraphOfCurrentRevision(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		ctx  context.Context
	}{
		{"machine-origin service token", serviceContext("", "")},
		{"user-origin service token of the event", serviceContext(tenantID, eventID)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindCurrentRevision(gomock.Any(), eventID).Return(publishedRevision(tenantID), nil)

			got, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetCurrentRevision(tc.ctx, application.GetCurrentRevisionInput{EventPublicID: eventID})
			if err != nil {
				t.Fatalf("GetCurrentRevision() error = %v", err)
			}

			if want := publishedRevision(tenantID).KernelGraph(); !reflect.DeepEqual(got, want) {
				t.Errorf("GetCurrentRevision() = %+v, want %+v", got, want)
			}
		})
	}
}

func TestGetCurrentRevisionRejectsUnauthorizedRequest(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		ctx     context.Context
		eventID string
		want    error
	}{
		{"missing event ID", serviceContext("", ""), "", application.ErrEventIDRequired},
		{"user-origin token of another event", serviceContext(tenantID, "0123456789abcdef"), eventID, tenantctx.ErrEventMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := application.NewGraphService(NewMockGraphRepository(gomock.NewController(t)), fakeTransactor{}, unconsultedEvents{t})

			if _, err := service.GetCurrentRevision(tc.ctx, application.GetCurrentRevisionInput{EventPublicID: tc.eventID}); !errors.Is(err, tc.want) {
				t.Errorf("GetCurrentRevision() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestGetCurrentRevisionRejectsRevisionOfAnotherTenant(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindCurrentRevision(gomock.Any(), eventID).Return(publishedRevision("ffffffffffffffff"), nil)

	_, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetCurrentRevision(serviceContext(tenantID, eventID), application.GetCurrentRevisionInput{EventPublicID: eventID})
	if !errors.Is(err, tenantctx.ErrMismatch) {
		t.Errorf("GetCurrentRevision() error = %v, want %v", err, tenantctx.ErrMismatch)
	}
}

func TestGetCurrentRevisionPropagatesUnpublishedEvent(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindCurrentRevision(gomock.Any(), eventID).Return(domain.PublishedRevision{}, repository.ErrGraphNotFound)

	_, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetCurrentRevision(serviceContext("", ""), application.GetCurrentRevisionInput{EventPublicID: eventID})
	if !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("GetCurrentRevision() error = %v, want %v", err, repository.ErrGraphNotFound)
	}
}

func TestGetDisplayNamesServesNonEmptyNamesAndAllRouteEndpointsOfCurrentRevision(t *testing.T) {
	t.Parallel()

	parts := domain.GraphDocument{
		Nodes: []domain.Node{
			{ID: "gate", Type: domain.NodeTypeGoal, Labels: map[string]string{"ja": "正門", "en": ""}},
			{ID: "hall", Type: domain.NodeTypeGoal, Labels: map[string]string{"ja": ""}},
			{ID: "shop", Type: domain.NodeTypeGoal, Labels: nil},
		},
		Edges: []domain.Edge{
			{ID: "r1", SourceNodeID: "gate", TargetNodeID: "hall", Direction: domain.EdgeDirectionBothWays, Label: new("連絡通路")},
			{ID: "r2", SourceNodeID: "hall", TargetNodeID: "shop", Direction: domain.EdgeDirectionOneWay, Label: new("")},
			{ID: "r3", SourceNodeID: "shop", TargetNodeID: "gate", Direction: domain.EdgeDirectionOneWay, Label: nil},
		},
	}.Parts()
	revision := publishedRevision(tenantID)
	revision.Kernel, revision.Labels = parts.Kernel, parts.Labels

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindCurrentRevision(gomock.Any(), eventID).Return(revision, nil)

	got, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetDisplayNames(serviceContext("", ""), application.GetDisplayNamesInput{EventPublicID: eventID})
	if err != nil {
		t.Fatalf("GetDisplayNames() error = %v", err)
	}

	want := domain.DisplayNames{
		RevisionID: revision.RevisionID,
		Points:     map[string]map[string]string{"gate": {"ja": "正門"}},
		Routes:     map[string]string{"r1": "連絡通路"},
		RouteEndpoints: map[string]domain.RouteEndpoints{
			"r1": {FromPointID: "gate", ToPointID: "hall"},
			"r2": {FromPointID: "hall", ToPointID: "shop"},
			"r3": {FromPointID: "shop", ToPointID: "gate"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetDisplayNames() = %+v, want %+v", got, want)
	}
}

func TestGetGatePointsServesTheGatesOfCurrentRevision(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		gates []domain.GateDesignation
		want  []string
	}{
		{"revision without gates", nil, []string{}},
		{"revision with gates", []domain.GateDesignation{{NodeID: "n1"}, {NodeID: "n1-peer"}}, []string{"n1", "n1-peer"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			revision := publishedRevision(tenantID)
			revision.Kernel.Gates = tc.gates

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindCurrentRevision(gomock.Any(), eventID).Return(revision, nil)

			got, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetGatePoints(serviceContext("", ""), application.GetGatePointsInput{EventPublicID: eventID})
			if err != nil {
				t.Fatalf("GetGatePoints() error = %v", err)
			}

			if want := (application.GatePoints{RevisionID: "0123456789abcdef", PointIDs: tc.want}); !reflect.DeepEqual(got, want) {
				t.Errorf("GetGatePoints() = %#v, want %#v", got, want)
			}
		})
	}
}

func TestGetPublishedGraphLaysTheCurrentLayoutOverTheCurrentRevision(t *testing.T) {
	t.Parallel()

	revision := publishedRevision(tenantID)
	revision.Kernel.Gates = []domain.GateDesignation{{NodeID: "n1"}}
	moved := document("n1")
	moved.Nodes[0].Layout = domain.Layout{X: 12, Y: 34}
	layout := moved.Parts().Layout

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindCurrentRevision(gomock.Any(), eventID).Return(revision, nil)
	graphs.EXPECT().FindLayout(gomock.Any(), domain.GraphRef{TenantPublicID: tenantID, EventPublicID: eventID}).Return(layout, nil)

	got, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetPublishedGraph(eventContext(tenantID, eventID), application.GetPublishedGraphInput{EventPublicID: eventID})
	if err != nil {
		t.Fatalf("GetPublishedGraph() error = %v", err)
	}

	want := application.PublishedGraph{RevisionID: "0123456789abcdef", Document: revision.Document(layout)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetPublishedGraph() = %+v, want %+v", got, want)
	}

	if got.Document.Nodes[0].Layout != (domain.Layout{X: 12, Y: 34}) || len(got.Document.Gates) != 1 {
		t.Errorf("GetPublishedGraph() document = %+v, want the current layout and the published gates", got.Document)
	}
}

func TestGetPublishedGraphRejectsUnservableRequest(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		ctx      context.Context
		eventID  string
		revision domain.PublishedRevision
		err      error
		want     error
	}{
		{"missing event ID", eventContext(tenantID, eventID), "", domain.PublishedRevision{}, nil, application.ErrEventIDRequired},
		{"no tenant claim", eventContext("", eventID), eventID, domain.PublishedRevision{}, nil, tenantctx.ErrMissing},
		{"other event", eventContext(tenantID, "0123456789abcdef"), eventID, domain.PublishedRevision{}, nil, tenantctx.ErrEventMismatch},
		{"unpublished event", eventContext(tenantID, eventID), eventID, domain.PublishedRevision{}, repository.ErrGraphNotFound, repository.ErrGraphNotFound},
		{"revision of another tenant", eventContext(tenantID, eventID), eventID, publishedRevision("ffffffffffffffff"), nil, tenantctx.ErrMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graphs := NewMockGraphRepository(gomock.NewController(t))
			if tc.err != nil || tc.revision.TenantPublicID != "" {
				graphs.EXPECT().FindCurrentRevision(gomock.Any(), eventID).Return(tc.revision, tc.err)
			}

			service := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t})
			if _, err := service.GetPublishedGraph(tc.ctx, application.GetPublishedGraphInput{EventPublicID: tc.eventID}); !errors.Is(err, tc.want) {
				t.Errorf("GetPublishedGraph() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestGetDisplayNamesAndGatePointsRejectUnservableRevision(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		revision domain.PublishedRevision
		err      error
		want     error
	}{
		{"unpublished event", domain.PublishedRevision{}, repository.ErrGraphNotFound, repository.ErrGraphNotFound},
		{"revision of another tenant", publishedRevision("ffffffffffffffff"), nil, tenantctx.ErrMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindCurrentRevision(gomock.Any(), eventID).Return(tc.revision, tc.err).Times(2)

			service := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t})
			ctx := serviceContext(tenantID, eventID)

			if _, err := service.GetDisplayNames(ctx, application.GetDisplayNamesInput{EventPublicID: eventID}); !errors.Is(err, tc.want) {
				t.Errorf("GetDisplayNames() error = %v, want %v", err, tc.want)
			}

			if _, err := service.GetGatePoints(ctx, application.GetGatePointsInput{EventPublicID: eventID}); !errors.Is(err, tc.want) {
				t.Errorf("GetGatePoints() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func pointMapping(nodeID string) domain.ObservationPointMapping {
	return domain.ObservationPointMapping{
		ObservationPointID: "cam-1",
		Anchor:             domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: nodeID},
	}
}

func mapObservationPoint(ctx context.Context, graphs repository.GraphRepository, mapping domain.ObservationPointMapping) (application.MappedObservationPoint, error) {
	return application.NewGraphService(graphs, fakeTransactor{}, activeEvent).MapObservationPoint(ctx, application.MapObservationPointInput{
		EventPublicID: eventID,
		Mapping:       mapping,
	})
}

func TestMapObservationPointSavesMappingAndNewDraftRevisionIDUnderLockInOneTransaction(t *testing.T) {
	t.Parallel()

	draft := draftKernel(t, tenantID, document("n1"))

	graphs := NewMockGraphRepository(gomock.NewController(t))
	meta, followUp := expectDraftRevisionIDSaved(t, graphs, draft, domain.Placements{Mappings: []domain.ObservationPointMapping{pointMapping("n1")}})
	gomock.InOrder(append([]any{
		graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draft, nil),
		graphs.EXPECT().FindPlacements(inTransaction, draft.GraphRef).Return(domain.Placements{}, nil),
		graphs.EXPECT().SaveObservationPointMapping(inTransaction, draft.GraphRef, pointMapping("n1")).Return(nil),
	}, followUp...)...)

	got, err := mapObservationPoint(eventContext(tenantID, eventID), graphs, pointMapping("n1"))
	if err != nil {
		t.Fatalf("MapObservationPoint() error = %v", err)
	}

	if want := (application.MappedObservationPoint{Mapping: pointMapping("n1"), Meta: meta}); !reflect.DeepEqual(got, want) {
		t.Errorf("MapObservationPoint() = %+v, want %+v", got, want)
	}

	if unmapped, _ := domain.RevisionID(draft.DocumentHash, domain.Placements{}); got.Meta.DraftRevisionID == unmapped {
		t.Errorf("MapObservationPoint() DraftRevisionID = %q, want it to differ from the draft without the mapping", unmapped)
	}
}

func TestMapObservationPointRejectsWithoutSaving(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		draft domain.DraftKernel
		want  error
	}{
		{"element missing from the draft", draftKernel(t, tenantID, document("n1")), domain.ErrAnchorTargetNotFound},
		{"graph of another tenant", draftKernel(t, "ffffffffffffffff", document("n2")), tenantctx.ErrMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(tc.draft, nil)

			if _, err := mapObservationPoint(eventContext(tenantID, eventID), graphs, pointMapping("n2")); !errors.Is(err, tc.want) {
				t.Errorf("MapObservationPoint() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestMapObservationPointRejectsUnauthorizedContext(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"other event", eventContext(tenantID, "0123456789abcdef"), tenantctx.ErrEventMismatch},
		{"no tenant claim", eventContext("", eventID), tenantctx.ErrMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := mapObservationPoint(tc.ctx, NewMockGraphRepository(gomock.NewController(t)), pointMapping("n1")); !errors.Is(err, tc.want) {
				t.Errorf("MapObservationPoint() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func unmapObservationPoint(ctx context.Context, graphs repository.GraphRepository) (domain.GraphMeta, error) {
	return application.NewGraphService(graphs, fakeTransactor{}, activeEvent).UnmapObservationPoint(ctx, application.UnmapObservationPointInput{
		EventPublicID:      eventID,
		ObservationPointID: "cam-1",
	})
}

func TestUnmapObservationPointSavesNewDraftRevisionIDUnderLockInOneTransaction(t *testing.T) {
	t.Parallel()

	draft := draftKernel(t, tenantID, document("n1"))

	graphs := NewMockGraphRepository(gomock.NewController(t))
	meta, followUp := expectDraftRevisionIDSaved(t, graphs, draft, domain.Placements{})
	gomock.InOrder(append([]any{
		graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draft, nil),
		graphs.EXPECT().RemoveObservationPointMapping(inTransaction, draft.GraphRef, "cam-1").Return(nil),
	}, followUp...)...)

	got, err := unmapObservationPoint(eventContext(tenantID, eventID), graphs)
	if err != nil {
		t.Fatalf("UnmapObservationPoint() error = %v", err)
	}

	if got != meta {
		t.Errorf("UnmapObservationPoint() = %+v, want %+v", got, meta)
	}
}

func TestUnmapObservationPointOfUnknownIDSavesNothing(t *testing.T) {
	t.Parallel()

	draft := draftKernel(t, tenantID, document("n1"))

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draft, nil)
	graphs.EXPECT().RemoveObservationPointMapping(inTransaction, draft.GraphRef, "cam-1").Return(repository.ErrObservationPointMappingNotFound)

	if _, err := unmapObservationPoint(eventContext(tenantID, eventID), graphs); !errors.Is(err, repository.ErrObservationPointMappingNotFound) {
		t.Errorf("UnmapObservationPoint() error = %v, want %v", err, repository.ErrObservationPointMappingNotFound)
	}
}

func TestUnmapObservationPointRejectsGraphOfAnotherTenant(t *testing.T) {
	t.Parallel()

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draftKernel(t, "ffffffffffffffff", document("n1")), nil)

	if _, err := unmapObservationPoint(eventContext(tenantID, eventID), graphs); !errors.Is(err, tenantctx.ErrMismatch) {
		t.Errorf("UnmapObservationPoint() error = %v, want %v", err, tenantctx.ErrMismatch)
	}
}

func TestGetObservationPointMappingsServesMappingsOfTheRequestedRevision(t *testing.T) {
	t.Parallel()

	revision := publishedRevision(tenantID)

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindRevision(gomock.Any(), eventID, revision.RevisionID).Return(revision, nil)

	got, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetObservationPointMappings(serviceContext("", ""), application.GetObservationPointMappingsInput{
		EventPublicID: eventID,
		RevisionID:    revision.RevisionID,
	})
	if err != nil {
		t.Fatalf("GetObservationPointMappings() error = %v", err)
	}

	want := application.ObservationPointMappings{RevisionID: revision.RevisionID, Mappings: revision.Placements.Mappings}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetObservationPointMappings() = %+v, want %+v", got, want)
	}
}

func TestGetObservationPointMappingsRejectsInvalidRequest(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		ctx      context.Context
		input    application.GetObservationPointMappingsInput
		revision domain.PublishedRevision
		err      error
		want     error
	}{
		{"missing revision ID", serviceContext("", ""), application.GetObservationPointMappingsInput{EventPublicID: eventID}, domain.PublishedRevision{}, nil, application.ErrRevisionIDRequired},
		{"unknown revision", serviceContext("", ""), application.GetObservationPointMappingsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef"}, domain.PublishedRevision{}, repository.ErrRevisionNotFound, repository.ErrRevisionNotFound},
		{"user-origin token of another event", serviceContext(tenantID, "0123456789abcdef"), application.GetObservationPointMappingsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef"}, publishedRevision(tenantID), nil, tenantctx.ErrEventMismatch},
		{"revision of another tenant", serviceContext(tenantID, eventID), application.GetObservationPointMappingsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef"}, publishedRevision("ffffffffffffffff"), nil, tenantctx.ErrMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindRevision(gomock.Any(), eventID, tc.input.RevisionID).Return(tc.revision, tc.err).MaxTimes(1)

			_, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetObservationPointMappings(tc.ctx, tc.input)
			if !errors.Is(err, tc.want) {
				t.Errorf("GetObservationPointMappings() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func qrLocation(nodeID string) domain.QrLocation {
	return domain.QrLocation{
		Name:   "Entrance poster",
		Kind:   "poster",
		Anchor: domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: nodeID},
	}
}

func TestSaveGraphRejectsRemovingPlacedElementWithoutSaving(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		placements domain.Placements
	}{
		{"observation point mapping", domain.Placements{Mappings: []domain.ObservationPointMapping{pointMapping("n1")}}},
		{"QR location", domain.Placements{QrLocations: []domain.QrLocation{qrLocation("n1")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindByEventPublicIDForUpdate(inTransaction, tenantID, eventID).Return(restoreGraph(t, document("n1"), tc.placements), nil)

			_, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).SaveGraph(eventContext(tenantID, eventID), application.SaveGraphInput{
				EventPublicID: eventID,
				Document:      document("n2"),
			})
			if !errors.Is(err, domain.ErrAnchorTargetNotFound) {
				t.Errorf("SaveGraph() error = %v, want %v", err, domain.ErrAnchorTargetNotFound)
			}
		})
	}
}

func TestMapObservationPointRejectsElementWithQrLocation(t *testing.T) {
	t.Parallel()

	draft := draftKernel(t, tenantID, document("n1"))

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draft, nil)
	graphs.EXPECT().FindPlacements(inTransaction, draft.GraphRef).Return(domain.Placements{QrLocations: []domain.QrLocation{qrLocation("n1")}}, nil)

	if _, err := mapObservationPoint(eventContext(tenantID, eventID), graphs, pointMapping("n1")); !errors.Is(err, domain.ErrPlacementConflict) {
		t.Errorf("MapObservationPoint() error = %v, want %v", err, domain.ErrPlacementConflict)
	}
}

func addQrLocation(graphs repository.GraphRepository, location domain.QrLocation) (application.PlacedQrLocation, error) {
	return application.NewGraphService(graphs, fakeTransactor{}, activeEvent).AddQrLocation(eventContext(tenantID, eventID), application.AddQrLocationInput{
		EventPublicID: eventID,
		QrLocation:    location,
	})
}

func TestAddQrLocationAssignsIDAndSavesWithNewDraftRevisionIDUnderLockInOneTransaction(t *testing.T) {
	t.Parallel()

	draft := draftKernel(t, tenantID, document("n1"))

	var saved domain.QrLocation

	graphs := NewMockGraphRepository(gomock.NewController(t))
	gomock.InOrder(
		graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draft, nil),
		graphs.EXPECT().FindPlacements(inTransaction, draft.GraphRef).Return(domain.Placements{QrLocations: []domain.QrLocation{qrLocation("n1")}}, nil),
		graphs.EXPECT().AddQrLocation(inTransaction, draft.GraphRef, gomock.Any()).DoAndReturn(func(_ context.Context, _ domain.GraphRef, location domain.QrLocation) error {
			saved = location

			return nil
		}),
		graphs.EXPECT().FindPlacements(inTransaction, draft.GraphRef).DoAndReturn(func(context.Context, domain.GraphRef) (domain.Placements, error) {
			return domain.Placements{QrLocations: []domain.QrLocation{qrLocation("n1"), saved}}, nil
		}),
		graphs.EXPECT().SaveDraftRevisionID(inTransaction, draft.GraphRef, gomock.Any()).Return(nil),
	)

	got, err := addQrLocation(graphs, qrLocation("n1"))
	if err != nil {
		t.Fatalf("AddQrLocation() error = %v", err)
	}

	if !revisionIDPattern.MatchString(got.QrLocation.ID) {
		t.Errorf("AddQrLocation() ID = %q, want 16 lowercase hex characters", got.QrLocation.ID)
	}

	want := qrLocation("n1")
	want.ID = got.QrLocation.ID

	if got.QrLocation != want || saved != want {
		t.Errorf("AddQrLocation() = %+v, saved %+v, want %+v", got.QrLocation, saved, want)
	}

	wantRevisionID, err := domain.RevisionID(draft.DocumentHash, domain.Placements{QrLocations: []domain.QrLocation{qrLocation("n1"), want}})
	if err != nil {
		t.Fatalf("RevisionID() error = %v", err)
	}

	if wantMeta := (domain.GraphMeta{EventPublicID: eventID, RevisionID: draft.RevisionID, DraftRevisionID: wantRevisionID}); got.Meta != wantMeta {
		t.Errorf("AddQrLocation() Meta = %+v, want %+v", got.Meta, wantMeta)
	}
}

func TestRemoveQrLocationSavesNewDraftRevisionIDUnderLockInOneTransaction(t *testing.T) {
	t.Parallel()

	draft := draftKernel(t, tenantID, document("n1"))

	graphs := NewMockGraphRepository(gomock.NewController(t))
	meta, followUp := expectDraftRevisionIDSaved(t, graphs, draft, domain.Placements{})
	gomock.InOrder(append([]any{
		graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draft, nil),
		graphs.EXPECT().RemoveQrLocation(inTransaction, draft.GraphRef, "qr-1").Return(nil),
	}, followUp...)...)

	got, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).RemoveQrLocation(eventContext(tenantID, eventID), application.RemoveQrLocationInput{
		EventPublicID: eventID,
		QrLocationID:  "qr-1",
	})
	if err != nil {
		t.Fatalf("RemoveQrLocation() error = %v", err)
	}

	if got != meta {
		t.Errorf("RemoveQrLocation() = %+v, want %+v", got, meta)
	}
}

func TestRemoveQrLocationOfUnknownIDSavesNothing(t *testing.T) {
	t.Parallel()

	draft := draftKernel(t, tenantID, document("n1"))

	graphs := NewMockGraphRepository(gomock.NewController(t))
	graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draft, nil)
	graphs.EXPECT().RemoveQrLocation(inTransaction, draft.GraphRef, "qr-1").Return(repository.ErrQrLocationNotFound)

	_, err := application.NewGraphService(graphs, fakeTransactor{}, activeEvent).RemoveQrLocation(eventContext(tenantID, eventID), application.RemoveQrLocationInput{
		EventPublicID: eventID,
		QrLocationID:  "qr-1",
	})
	if !errors.Is(err, repository.ErrQrLocationNotFound) {
		t.Errorf("RemoveQrLocation() error = %v, want %v", err, repository.ErrQrLocationNotFound)
	}
}

func TestAddQrLocationRejectsWithoutSaving(t *testing.T) {
	t.Parallel()

	unnamed := qrLocation("n1")
	unnamed.Name = ""

	for _, tc := range []struct {
		name       string
		location   domain.QrLocation
		placements domain.Placements
		want       error
	}{
		{"element with a camera mapping", qrLocation("n1"), domain.Placements{Mappings: []domain.ObservationPointMapping{pointMapping("n1")}}, domain.ErrPlacementConflict},
		{"element missing from the draft", qrLocation("n2"), domain.Placements{}, domain.ErrAnchorTargetNotFound},
		{"missing name", unnamed, domain.Placements{}, domain.ErrInvalidQrLocation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindDraftKernelForUpdate(inTransaction, tenantID, eventID).Return(draftKernel(t, tenantID, document("n1")), nil)
			graphs.EXPECT().FindPlacements(inTransaction, gomock.Any()).Return(tc.placements, nil).MaxTimes(1)

			if _, err := addQrLocation(graphs, tc.location); !errors.Is(err, tc.want) {
				t.Errorf("AddQrLocation() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestGetQrLocationsServesLocationsOfTheRequestedRevision(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name           string
		tenantPublicID string
	}{
		{"requested tenant matching the revision's", tenantID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			revision := publishedRevision(tenantID)

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindRevision(gomock.Any(), eventID, revision.RevisionID).Return(revision, nil)

			got, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetQrLocations(serviceContext("", ""), application.GetQrLocationsInput{
				EventPublicID:  eventID,
				RevisionID:     revision.RevisionID,
				TenantPublicID: tc.tenantPublicID,
			})
			if err != nil {
				t.Fatalf("GetQrLocations() error = %v", err)
			}

			if want := (application.QrLocations{RevisionID: revision.RevisionID, QrLocations: revision.Placements.QrLocations}); !reflect.DeepEqual(got, want) {
				t.Errorf("GetQrLocations() = %+v, want %+v", got, want)
			}
		})
	}
}

func TestGetQrLocationsRejectsInvalidRequest(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		ctx      context.Context
		input    application.GetQrLocationsInput
		revision domain.PublishedRevision
		err      error
		want     error
	}{
		{"missing event ID", serviceContext("", ""), application.GetQrLocationsInput{RevisionID: "0123456789abcdef"}, domain.PublishedRevision{}, nil, application.ErrEventIDRequired},
		{"missing revision ID", serviceContext("", ""), application.GetQrLocationsInput{EventPublicID: eventID}, domain.PublishedRevision{}, nil, application.ErrRevisionIDRequired},
		{"unknown revision", serviceContext("", ""), application.GetQrLocationsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef"}, domain.PublishedRevision{}, repository.ErrRevisionNotFound, repository.ErrRevisionNotFound},
		{"user-origin token of another event", serviceContext(tenantID, "0123456789abcdef"), application.GetQrLocationsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef"}, publishedRevision(tenantID), nil, tenantctx.ErrEventMismatch},
		{"revision of another tenant", serviceContext(tenantID, eventID), application.GetQrLocationsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef"}, publishedRevision("ffffffffffffffff"), nil, tenantctx.ErrMismatch},
		{"missing tenant ID", serviceContext("", ""), application.GetQrLocationsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef"}, publishedRevision(tenantID), nil, application.ErrTenantIDRequired},
		{"requested tenant other than the revision's on a machine-origin call", serviceContext("", ""), application.GetQrLocationsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef", TenantPublicID: "ffffffffffffffff"}, publishedRevision(tenantID), nil, tenantctx.ErrMismatch},
		{"requested tenant other than the revision's under a matching claim", serviceContext(tenantID, eventID), application.GetQrLocationsInput{EventPublicID: eventID, RevisionID: "0123456789abcdef", TenantPublicID: "ffffffffffffffff"}, publishedRevision(tenantID), nil, tenantctx.ErrMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			graphs := NewMockGraphRepository(gomock.NewController(t))
			graphs.EXPECT().FindRevision(gomock.Any(), eventID, tc.input.RevisionID).Return(tc.revision, tc.err).MaxTimes(1)

			_, err := application.NewGraphService(graphs, fakeTransactor{}, unconsultedEvents{t}).GetQrLocations(tc.ctx, tc.input)
			if !errors.Is(err, tc.want) {
				t.Errorf("GetQrLocations() error = %v, want %v", err, tc.want)
			}
		})
	}
}
