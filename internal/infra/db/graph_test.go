package db

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	internaljwt "github.com/pj-hoakari/internal-jwt-handling"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/application"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/domain"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/repository"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/tenantctx"
)

const (
	ownerTenant = "a1b2c3d4e5f60718"
	otherTenant = "ffffffffffffffff"
	graphEvent  = "fedcba9876543210"
)

func newTestGraphRepository(t *testing.T) *PostgresGraphRepository {
	t.Helper()

	if _, err := testDB.Exec(`TRUNCATE guide_map_layouts, qr_locations, observation_point_mappings, graph_revisions, graph_layouts, graph_drafts, graphs`); err != nil {
		t.Fatalf("truncate graph tables: %v", err)
	}

	return NewPostgresGraphRepository(testDB)
}

func newGraph(t *testing.T, tenantPublicID string, document domain.GraphDocument) domain.Graph {
	t.Helper()

	graph, err := domain.NewGraph(tenantPublicID, graphEvent, document)
	if err != nil {
		t.Fatalf("NewGraph() error = %v", err)
	}

	return graph
}

func singleNode(id string) domain.GraphDocument {
	return domain.GraphDocument{
		Nodes: []domain.Node{{ID: id, Type: domain.NodeTypeGoal}, {ID: id + "-peer", Type: domain.NodeTypeGoal}},
		Edges: []domain.Edge{{ID: id + "-route", SourceNodeID: id, TargetNodeID: id + "-peer", Direction: domain.EdgeDirectionBothWays}},
	}
}

func ptr[T any](v T) *T { return &v }

func richDocument() domain.GraphDocument {
	return domain.GraphDocument{
		Nodes: []domain.Node{
			{
				ID: "n2", Type: domain.NodeTypeGoal, Labels: map[string]string{"ja": "正門", "en": "Main gate"},
				GroupID: "g2", Layout: domain.Layout{X: 1.5, Y: -2.25, Width: ptr(10.0), Height: ptr(0.1)},
			},
			{ID: "n1", Type: domain.NodeTypeTransitOnly, Labels: nil, GroupID: "", Layout: domain.Layout{X: 0, Y: 3}},
			{ID: "n3", Type: domain.NodeTypeGoalTransitMixed, Labels: map[string]string{}, Layout: domain.Layout{Width: ptr(2.0)}},
			{ID: "x1", Type: domain.NodeTypeExternal, Labels: map[string]string{"ja": "南口"}, Layout: domain.Layout{X: -50, Y: 0}},
			{ID: "x2", Type: domain.NodeTypeExternal, Layout: domain.Layout{X: 50, Y: 0}},
		},
		Groups: []domain.Group{
			{ID: "g1", Labels: map[string]string{"ja": "東棟"}, MinWidth: ptr(30.0), MinHeight: ptr(40.0), Layout: domain.Layout{X: 5, Y: 6, Width: ptr(70.0), Height: ptr(80.0)}},
			{ID: "g2", Labels: nil, ParentGroupID: "g1", Layout: domain.Layout{X: 1, Y: 2}},
		},
		Edges: []domain.Edge{
			{ID: "e2", SourceNodeID: "n2", TargetNodeID: "n1", Direction: domain.EdgeDirectionOneWay, Label: ptr("階段")},
			{ID: "e1", SourceNodeID: "n1", TargetNodeID: "n3", Direction: domain.EdgeDirectionBothWays, Label: nil, DirectionChangeable: true, CapacityHint: ptr(25.0)},
			{ID: "e3", SourceNodeID: "n3", TargetNodeID: "n2", Direction: domain.EdgeDirectionOneWay, Label: ptr("")},
			{ID: "in", SourceNodeID: "x1", TargetNodeID: "n1", Direction: domain.EdgeDirectionOneWay, Label: ptr("入場")},
			{ID: "out", SourceNodeID: "n1", TargetNodeID: "x2", Direction: domain.EdgeDirectionBothWays},
		},
	}
}

func assertDraft(t *testing.T, repo *PostgresGraphRepository, want domain.Graph) {
	t.Helper()

	got, err := repo.FindByEventPublicIDForUpdate(context.Background(), want.TenantPublicID(), want.EventPublicID())
	if err != nil {
		t.Fatalf("FindByEventPublicIDForUpdate() error = %v", err)
	}

	if !reflect.DeepEqual(got.Draft(), want.Draft()) {
		t.Errorf("loaded draft = %#v, want %#v", got.Draft(), want.Draft())
	}

	if got.TenantPublicID() != want.TenantPublicID() || got.EventPublicID() != want.EventPublicID() {
		t.Errorf("loaded owner = %s/%s, want %s/%s", got.TenantPublicID(), got.EventPublicID(), want.TenantPublicID(), want.EventPublicID())
	}

	if got.DraftRevisionID() != want.DraftRevisionID() {
		t.Errorf("loaded DraftRevisionID() = %q, want %q", got.DraftRevisionID(), want.DraftRevisionID())
	}

	if got.RevisionID() != want.RevisionID() {
		t.Errorf("loaded RevisionID() = %q, want %q", got.RevisionID(), want.RevisionID())
	}
}

func TestPostgresGraphRepositorySaveThenFind(t *testing.T) {
	repo := newTestGraphRepository(t)
	graph := newGraph(t, ownerTenant, richDocument())

	if err := repo.Save(context.Background(), graph); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	assertDraft(t, repo, graph)

	var revisionID string
	if err := testDB.Get(&revisionID, `SELECT revision_id FROM graph_drafts WHERE event_public_id = $1`, graphEvent); err != nil {
		t.Fatalf("select stored revision ID: %v", err)
	}

	if revisionID != graph.DraftRevisionID() {
		t.Errorf("stored revision_id = %q, want %q", revisionID, graph.DraftRevisionID())
	}
}

func TestPostgresGraphRepositorySaveOverwritesDraft(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	if err := repo.Save(ctx, newGraph(t, ownerTenant, singleNode("old"))); err != nil {
		t.Fatalf("first Save() error = %v", err)
	}

	second := newGraph(t, ownerTenant, singleNode("new"))
	if err := repo.Save(ctx, second); err != nil {
		t.Fatalf("second Save() error = %v", err)
	}

	assertDraft(t, repo, second)

	var drafts int
	if err := testDB.Get(&drafts, `SELECT COUNT(*) FROM graph_drafts`); err != nil {
		t.Fatalf("count drafts: %v", err)
	}

	if drafts != 1 {
		t.Errorf("draft rows = %d, want 1", drafts)
	}
}

func TestPostgresGraphRepositorySaveRejectsOtherTenant(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	owned := newGraph(t, ownerTenant, singleNode("owner"))
	if err := repo.Save(ctx, owned); err != nil {
		t.Fatalf("owner Save() error = %v", err)
	}

	if err := repo.Save(ctx, newGraph(t, otherTenant, singleNode("intruder"))); !errors.Is(err, tenantctx.ErrMismatch) {
		t.Fatalf("other tenant Save() error = %v, want %v", err, tenantctx.ErrMismatch)
	}

	assertDraft(t, repo, owned)
}

func TestPostgresGraphRepositoryFindScopesByTenant(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	if err := repo.Save(ctx, newGraph(t, ownerTenant, singleNode("n1"))); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	if _, err := repo.FindByEventPublicIDForUpdate(ctx, otherTenant, graphEvent); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("FindByEventPublicIDForUpdate() with other tenant error = %v, want %v", err, repository.ErrGraphNotFound)
	}

	if _, err := repo.FindByEventPublicIDForUpdate(ctx, ownerTenant, "0123456789abcdef"); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("FindByEventPublicIDForUpdate() with unknown event error = %v, want %v", err, repository.ErrGraphNotFound)
	}
}

func TestPostgresGraphRepositoryFindForUpdateSerializesWriters(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	if err := repo.Save(ctx, newGraph(t, ownerTenant, singleNode("n1"))); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	lock := func(ctx context.Context) error {
		_, err := repo.FindByEventPublicIDForUpdate(ctx, ownerTenant, graphEvent)

		return err
	}

	var contenderErr error

	err := repo.WithinTransaction(ctx, func(txCtx context.Context) error {
		if err := lock(txCtx); err != nil {
			return err
		}

		waitCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()

		contenderErr = repo.WithinTransaction(waitCtx, lock)

		return nil
	})
	if err != nil {
		t.Fatalf("WithinTransaction() error = %v", err)
	}

	if contenderErr == nil {
		t.Error("second FindByEventPublicIDForUpdate() while the first transaction holds the lock succeeded, want it to wait until the deadline")
	}

	if err := repo.WithinTransaction(ctx, lock); err != nil {
		t.Errorf("FindByEventPublicIDForUpdate() after the holder committed error = %v", err)
	}
}

func TestPostgresGraphRepositoryFindReadsTheLockedGraphWithoutWaiting(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()
	graph := newGraph(t, ownerTenant, richDocument())

	if err := repo.Save(ctx, graph); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	if err := repo.Publish(ctx, graph.Ref(), graph.Placements()); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	var locked, read domain.Graph

	err := repo.WithinTransaction(ctx, func(txCtx context.Context) error {
		var err error
		if locked, err = repo.FindByEventPublicIDForUpdate(txCtx, ownerTenant, graphEvent); err != nil {
			return err
		}

		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()

		read, err = repo.FindByEventPublicID(readCtx, ownerTenant, graphEvent)

		return err
	})
	if err != nil {
		t.Fatalf("FindByEventPublicID() while the graph is locked error = %v", err)
	}

	if !reflect.DeepEqual(read, locked) {
		t.Errorf("FindByEventPublicID() = %#v, want the graph FindByEventPublicIDForUpdate() read: %#v", read, locked)
	}

	if read.RevisionID() == "" {
		t.Error("FindByEventPublicID() RevisionID() is empty, want the published revision")
	}
}

func TestPostgresGraphRepositoryFindDraftKernelForUpdateReadsTheKernelAndLabelsWithoutTheLayout(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()
	published := publishGraph(t, repo, saveGraph(t, repo, singleNode("a")))
	graph := saveGraph(t, repo, richDocument())

	if _, err := testDB.Exec(`DELETE FROM graph_layouts`); err != nil {
		t.Fatalf("delete graph layouts: %v", err)
	}

	got, err := repo.FindDraftKernelForUpdate(ctx, ownerTenant, graphEvent)
	if err != nil {
		t.Fatalf("FindDraftKernelForUpdate() without a layout error = %v", err)
	}

	want := domain.DraftKernel{GraphRef: graph.Ref(), Kernel: graph.DraftParts().Kernel, Labels: graph.DraftParts().Labels, DocumentHash: graph.DocumentHash(), RevisionID: published.RevisionID()}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FindDraftKernelForUpdate() = %#v, want %#v", got, want)
	}

	if _, err := repo.FindDraftKernelForUpdate(ctx, otherTenant, graphEvent); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("FindDraftKernelForUpdate() with other tenant error = %v, want %v", err, repository.ErrGraphNotFound)
	}
}

func TestPostgresGraphRepositoryFindDraftKernelForUpdateWaitsForSaveGraphLock(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	saveGraph(t, repo, singleNode("n1"))

	var contenderErr error

	err := repo.WithinTransaction(ctx, func(txCtx context.Context) error {
		if _, err := repo.FindByEventPublicIDForUpdate(txCtx, ownerTenant, graphEvent); err != nil {
			return err
		}

		waitCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()

		contenderErr = repo.WithinTransaction(waitCtx, func(ctx context.Context) error {
			_, err := repo.FindDraftKernelForUpdate(ctx, ownerTenant, graphEvent)

			return err
		})

		return nil
	})
	if err != nil {
		t.Fatalf("WithinTransaction() error = %v", err)
	}

	if contenderErr == nil {
		t.Error("FindDraftKernelForUpdate() while FindByEventPublicIDForUpdate() holds the lock succeeded, want it to wait until the deadline")
	}
}

func TestPostgresGraphRepositoryFindDraftRevisionForUpdateReadsTheSavedRevision(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()
	graph := saveGraph(t, repo, richDocument())

	got, err := repo.FindDraftRevisionForUpdate(ctx, ownerTenant, graphEvent)
	if err != nil {
		t.Fatalf("FindDraftRevisionForUpdate() error = %v", err)
	}

	want := domain.DraftRevision{GraphRef: graph.Ref(), RevisionID: graph.DraftRevisionID(), Kernel: graph.DraftParts().Kernel, Labels: graph.DraftParts().Labels}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FindDraftRevisionForUpdate() = %+v, want %+v", got, want)
	}

	if _, err := repo.FindDraftRevisionForUpdate(ctx, otherTenant, graphEvent); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("FindDraftRevisionForUpdate() with other tenant error = %v, want %v", err, repository.ErrGraphNotFound)
	}
}

type callerTenantEvents struct{}

func (callerTenantEvents) FindEvent(ctx context.Context, eventPublicID string) (domain.Event, error) {
	tenantPublicID, _ := tenantctx.TenantPublicIDFromContext(ctx)

	return domain.NewEvent(eventPublicID, tenantPublicID, false), nil
}

func TestSaveGraphOfAnotherTenantLeavesOwnerDraft(t *testing.T) {
	repo := newTestGraphRepository(t)
	service := application.NewGraphService(repo, repo, callerTenantEvents{})

	save := func(tenantPublicID string, document domain.GraphDocument) (domain.Graph, error) {
		ctx := internaljwt.ContextWithClaims(context.Background(), internaljwt.Claims{
			TokenUse:       internaljwt.TokenUseEventAccess,
			TenantPublicID: tenantPublicID,
			EventPublicID:  graphEvent,
		})

		return service.SaveGraph(ctx, application.SaveGraphInput{EventPublicID: graphEvent, Document: &document})
	}

	owned, err := save(ownerTenant, singleNode("owner"))
	if err != nil {
		t.Fatalf("owner SaveGraph() error = %v", err)
	}

	if _, err := save(otherTenant, singleNode("intruder")); !errors.Is(err, tenantctx.ErrMismatch) {
		t.Fatalf("other tenant SaveGraph() error = %v, want %v", err, tenantctx.ErrMismatch)
	}

	assertDraft(t, repo, owned)

	var graphs int
	if err := testDB.Get(&graphs, `SELECT COUNT(*) FROM graphs WHERE tenant_public_id = $1`, otherTenant); err != nil {
		t.Fatalf("count graphs of the other tenant: %v", err)
	}

	if graphs != 0 {
		t.Errorf("graphs owned by the other tenant = %d, want 0", graphs)
	}
}

func saveGraph(t *testing.T, repo *PostgresGraphRepository, document domain.GraphDocument) domain.Graph {
	t.Helper()

	graph := newGraph(t, ownerTenant, document)
	if err := repo.Save(context.Background(), graph); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	return graph
}

func publishGraph(t *testing.T, repo *PostgresGraphRepository, graph domain.Graph) domain.Graph {
	t.Helper()

	if err := repo.Publish(context.Background(), graph.Ref(), graph.Placements()); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	return graph.Published()
}

func countRevisions(t *testing.T) int {
	t.Helper()

	var revisions int
	if err := testDB.Get(&revisions, `SELECT COUNT(*) FROM graph_revisions`); err != nil {
		t.Fatalf("count revisions: %v", err)
	}

	return revisions
}

func TestPostgresGraphRepositoryPublishCopiesDraft(t *testing.T) {
	repo := newTestGraphRepository(t)
	published := publishGraph(t, repo, saveGraph(t, repo, richDocument()))

	var copies int
	if err := testDB.Get(&copies, `
		SELECT COUNT(*) FROM graph_revisions r
		JOIN graph_drafts d USING (event_public_id, tenant_public_id, revision_id)
		WHERE r.kernel = d.kernel AND r.labels = d.labels`); err != nil {
		t.Fatalf("count revisions equal to the draft: %v", err)
	}

	if copies != 1 || countRevisions(t) != 1 {
		t.Errorf("revisions equal to the draft = %d of %d, want 1 of 1", copies, countRevisions(t))
	}

	assertDraft(t, repo, published)
}

func TestPostgresGraphRepositorySavesLayoutApartFromPublishedRevision(t *testing.T) {
	repo := newTestGraphRepository(t)
	published := publishGraph(t, repo, saveGraph(t, repo, richDocument()))

	moved := richDocument()
	moved.Nodes[0].Layout = domain.Layout{X: 100, Y: 200}
	moved.Groups[0].MinWidth = ptr(90.0)
	moved.Edges[3].SourceNodeID, moved.Edges[4].TargetNodeID = "x2", "x1"

	relaidOut := saveGraph(t, repo, moved)

	got, err := repo.FindByEventPublicIDForUpdate(context.Background(), ownerTenant, graphEvent)
	if err != nil {
		t.Fatalf("FindByEventPublicIDForUpdate() error = %v", err)
	}

	if !reflect.DeepEqual(got.Draft(), relaidOut.Draft()) {
		t.Errorf("loaded draft = %#v, want the moved layout %#v", got.Draft(), relaidOut.Draft())
	}

	if got.DraftRevisionID() != published.RevisionID() || got.RevisionID() != published.RevisionID() {
		t.Errorf("after moving the layout DraftRevisionID() = %q, RevisionID() = %q, want both %q",
			got.DraftRevisionID(), got.RevisionID(), published.RevisionID())
	}
}

func TestPostgresGraphRepositoryRepublishMakesOlderRevisionCurrent(t *testing.T) {
	repo := newTestGraphRepository(t)

	first := publishGraph(t, repo, saveGraph(t, repo, singleNode("a")))
	publishGraph(t, repo, saveGraph(t, repo, singleNode("b")))
	saveGraph(t, repo, singleNode("a"))
	publishGraph(t, repo, first)

	assertDraft(t, repo, first)

	if got := countRevisions(t); got != 2 {
		t.Errorf("revision rows = %d, want 2", got)
	}
}

func TestPostgresGraphRepositoryPublishWithoutOwnedDraftWritesNothing(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	if err := repo.Publish(ctx, newGraph(t, ownerTenant, singleNode("n1")).Ref(), domain.Placements{}); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("Publish() without a draft error = %v, want %v", err, repository.ErrGraphNotFound)
	}

	saveGraph(t, repo, singleNode("n1"))

	if err := repo.Publish(ctx, newGraph(t, otherTenant, singleNode("n1")).Ref(), domain.Placements{}); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("Publish() by another tenant error = %v, want %v", err, repository.ErrGraphNotFound)
	}

	if got := countRevisions(t); got != 0 {
		t.Errorf("revision rows = %d, want 0", got)
	}
}

func TestPostgresGraphRepositoryFindReportsEditingAgainstCurrentRevision(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	published := publishGraph(t, repo, saveGraph(t, repo, singleNode("a")))
	saveGraph(t, repo, singleNode("b"))

	editing, err := repo.FindByEventPublicIDForUpdate(ctx, ownerTenant, graphEvent)
	if err != nil {
		t.Fatalf("FindByEventPublicIDForUpdate() error = %v", err)
	}

	if editing.RevisionID() != published.RevisionID() || editing.DraftRevisionID() == editing.RevisionID() {
		t.Errorf("after editing RevisionID() = %q, DraftRevisionID() = %q, want revision %q and a different draft",
			editing.RevisionID(), editing.DraftRevisionID(), published.RevisionID())
	}

	saveGraph(t, repo, singleNode("a"))

	assertDraft(t, repo, published)
}

func TestPostgresGraphRepositoryFindCurrentRevisionOfEvent(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	if _, err := repo.FindCurrentRevision(ctx, graphEvent); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("FindCurrentRevision() before publishing error = %v, want %v", err, repository.ErrGraphNotFound)
	}

	publishGraph(t, repo, saveGraph(t, repo, singleNode("old")))
	current := publishGraph(t, repo, saveGraph(t, repo, richDocument()))

	otherEvent, err := domain.NewGraph(otherTenant, "0123456789abcdef", singleNode("elsewhere"))
	if err != nil {
		t.Fatalf("NewGraph() error = %v", err)
	}

	if err := repo.Save(ctx, otherEvent); err != nil {
		t.Fatalf("Save() of another event error = %v", err)
	}

	publishGraph(t, repo, otherEvent)

	got, err := repo.FindCurrentRevision(ctx, graphEvent)
	if err != nil {
		t.Fatalf("FindCurrentRevision() error = %v", err)
	}

	want := domain.PublishedRevision{
		TenantPublicID: ownerTenant,
		EventPublicID:  graphEvent,
		RevisionID:     current.RevisionID(),
		Kernel: domain.GraphKernel{
			Points: []domain.Point{
				{ID: "n1", Type: domain.PointTypeTransitOnly, Boundary: &domain.PointBoundary{Direction: domain.BoundaryDirectionEntryAndExit, Active: true}},
				{ID: "n2", Type: domain.PointTypeGoal, Boundary: nil},
				{ID: "n3", Type: domain.PointTypeGoalTransitMixed, Boundary: nil},
			},
			Routes: []domain.Route{
				{ID: "e1", FromPointID: "n1", ToPointID: "n3", Direction: domain.DirectionAttributeBothWays, DirectionChangeable: true, CapacityHint: ptr(25.0)},
				{ID: "e2", FromPointID: "n2", ToPointID: "n1", Direction: domain.DirectionAttributeOneWay},
				{ID: "e3", FromPointID: "n3", ToPointID: "n2", Direction: domain.DirectionAttributeOneWay},
			},
		},
		Labels: richDocument().Parts().Labels,
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("FindCurrentRevision() = %+v, want %+v", got, want)
	}
}

func TestPostgresGraphRepositoryFindRevisionServesThePlacementsPublishedWithIt(t *testing.T) {
	repo, service, graph := placedGraph(t)
	ctx := editingContext()

	added, err := service.AddQrLocation(ctx, application.AddQrLocationInput{
		EventPublicID: graphEvent,
		QrLocation:    domain.QrLocation{Name: "Gate poster", Kind: "poster", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: "gate"}},
	})
	if err != nil {
		t.Fatalf("AddQrLocation() error = %v", err)
	}

	editing, err := repo.FindByEventPublicID(context.Background(), ownerTenant, graphEvent)
	if err != nil {
		t.Fatalf("FindByEventPublicID() error = %v", err)
	}

	if editing.DraftRevisionID() != added.Meta.DraftRevisionID || editing.DraftRevisionID() == graph.DraftRevisionID() {
		t.Errorf("FindByEventPublicID() DraftRevisionID() = %q, want the revision saved by AddQrLocation() %q", editing.DraftRevisionID(), added.Meta.DraftRevisionID)
	}

	first, err := service.PublishRevision(ctx, application.PublishRevisionInput{EventPublicID: graphEvent})
	if err != nil {
		t.Fatalf("PublishRevision() error = %v", err)
	}

	firstPlacements := domain.Placements{Mappings: []domain.ObservationPointMapping{}, QrLocations: []domain.QrLocation{added.QrLocation}}

	if _, err := service.MapObservationPoint(ctx, application.MapObservationPointInput{EventPublicID: graphEvent, Mapping: routeMapping("cam-1", "e1", 0.5)}); err != nil {
		t.Fatalf("MapObservationPoint() error = %v", err)
	}

	if _, err := service.RemoveQrLocation(ctx, application.RemoveQrLocationInput{EventPublicID: graphEvent, QrLocationID: added.QrLocation.ID}); err != nil {
		t.Fatalf("RemoveQrLocation() error = %v", err)
	}

	assertRevision := func(revisionID string, want domain.Placements) {
		t.Helper()

		got, err := repo.FindRevision(context.Background(), graphEvent, revisionID)
		if err != nil {
			t.Fatalf("FindRevision(%q) error = %v", revisionID, err)
		}

		if got.RevisionID != revisionID || got.TenantPublicID != ownerTenant || !reflect.DeepEqual(got.Kernel, graph.DraftParts().Kernel) {
			t.Errorf("FindRevision(%q) = %+v, want that revision of the saved kernel", revisionID, got)
		}

		if !reflect.DeepEqual(got.Placements, want) {
			t.Errorf("FindRevision(%q) placements = %+v, want %+v", revisionID, got.Placements, want)
		}
	}

	assertRevision(first.RevisionID, firstPlacements)

	second, err := service.PublishRevision(ctx, application.PublishRevisionInput{EventPublicID: graphEvent})
	if err != nil {
		t.Fatalf("PublishRevision() error = %v", err)
	}

	assertRevision(second.RevisionID, domain.Placements{Mappings: []domain.ObservationPointMapping{routeMapping("cam-1", "e1", 0.5)}, QrLocations: []domain.QrLocation{}})
	assertRevision(first.RevisionID, firstPlacements)

	if _, err := repo.FindRevision(context.Background(), graphEvent, graph.DraftRevisionID()); !errors.Is(err, repository.ErrRevisionNotFound) {
		t.Errorf("FindRevision() of a never published draft error = %v, want %v", err, repository.ErrRevisionNotFound)
	}

	if _, err := repo.FindRevision(context.Background(), "0123456789abcdef", first.RevisionID); !errors.Is(err, repository.ErrRevisionNotFound) {
		t.Errorf("FindRevision() of another event error = %v, want %v", err, repository.ErrRevisionNotFound)
	}
}

func TestPostgresGraphRepositoryPublishesGatesWithTheRevision(t *testing.T) {
	repo := newTestGraphRepository(t)

	gated := richDocument()
	gated.Gates = []domain.GateDesignation{{NodeID: "n2"}, {NodeID: "n1"}}
	published := publishGraph(t, repo, saveGraph(t, repo, gated))
	saveGraph(t, repo, richDocument())

	got, err := repo.FindCurrentRevision(context.Background(), graphEvent)
	if err != nil {
		t.Fatalf("FindCurrentRevision() error = %v", err)
	}

	if want := []domain.GateDesignation{{NodeID: "n1"}, {NodeID: "n2"}}; got.RevisionID != published.RevisionID() || !reflect.DeepEqual(got.Kernel.Gates, want) {
		t.Errorf("FindCurrentRevision() = revision %q with gates %v, want revision %q with gates %v", got.RevisionID, got.Kernel.Gates, published.RevisionID(), want)
	}
}

func TestPostgresGraphRepositoryFindLayoutReadsTheLatestLayoutOfTheOwner(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()
	owner := domain.GraphRef{TenantPublicID: ownerTenant, EventPublicID: graphEvent}

	if _, err := repo.FindLayout(ctx, owner); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("FindLayout() before saving error = %v, want %v", err, repository.ErrGraphNotFound)
	}

	publishGraph(t, repo, saveGraph(t, repo, richDocument()))

	moved := richDocument()
	moved.Nodes[0].Layout = domain.Layout{X: 100, Y: 200}
	saveGraph(t, repo, moved)

	got, err := repo.FindLayout(ctx, owner)
	if err != nil {
		t.Fatalf("FindLayout() error = %v", err)
	}

	if want := moved.Parts().Layout; !reflect.DeepEqual(got, want) {
		t.Errorf("FindLayout() = %+v, want the latest layout %+v", got, want)
	}

	if _, err := repo.FindLayout(ctx, domain.GraphRef{TenantPublicID: otherTenant, EventPublicID: graphEvent}); !errors.Is(err, repository.ErrGraphNotFound) {
		t.Errorf("FindLayout() of another tenant error = %v, want %v", err, repository.ErrGraphNotFound)
	}
}
