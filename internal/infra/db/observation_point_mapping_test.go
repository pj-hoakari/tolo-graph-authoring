package db

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/pj-hoakari/tolo-graph-authoring/internal/application"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/domain"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/repository"
	"github.com/pj-hoakari/tolo-graph-authoring/internal/tenantctx"
)

func routeMapping(observationPointID, routeID string, position float64) domain.ObservationPointMapping {
	return domain.ObservationPointMapping{
		ObservationPointID: observationPointID,
		Anchor:             domain.GraphAnchor{Kind: domain.AnchorKindRoute, ElementID: routeID, RoutePosition: &position},
	}
}

func TestObservationPointMappedThroughServiceIsSuppliedOnceItsRevisionIsPublished(t *testing.T) {
	_, service, _ := placedGraph(t)
	editing := editingContext()

	before, err := service.PublishRevision(editing, application.PublishRevisionInput{EventPublicID: graphEvent})
	if err != nil {
		t.Fatalf("PublishRevision() error = %v", err)
	}

	pointMapping := domain.ObservationPointMapping{
		ObservationPointID: "cam-2",
		Anchor:             domain.GraphAnchor{Kind: domain.AnchorKindPoint, ElementID: "gate"},
	}

	var mapped application.MappedObservationPoint

	for _, mapping := range []domain.ObservationPointMapping{pointMapping, routeMapping("cam-1", "e1", 0.25), routeMapping("cam-1", "e1", 0.75)} {
		mapped, err = service.MapObservationPoint(editing, application.MapObservationPointInput{EventPublicID: graphEvent, Mapping: mapping})
		if err != nil {
			t.Fatalf("MapObservationPoint(%+v) error = %v", mapping, err)
		}
	}

	if mapped.Meta.RevisionID != before.RevisionID || mapped.Meta.DraftRevisionID == before.RevisionID {
		t.Errorf("MapObservationPoint() meta = %+v, want published revision %q and a new draft revision", mapped.Meta, before.RevisionID)
	}

	getMappings := func(revisionID string) application.ObservationPointMappings {
		t.Helper()

		got, err := service.GetObservationPointMappings(context.Background(), application.GetObservationPointMappingsInput{EventPublicID: graphEvent, RevisionID: revisionID})
		if err != nil {
			t.Fatalf("GetObservationPointMappings(%q) error = %v", revisionID, err)
		}

		return got
	}

	if got, want := getMappings(before.RevisionID), (application.ObservationPointMappings{RevisionID: before.RevisionID, Mappings: []domain.ObservationPointMapping{}}); !reflect.DeepEqual(got, want) {
		t.Errorf("GetObservationPointMappings() before publishing the mappings = %+v, want %+v", got, want)
	}

	after, err := service.PublishRevision(editing, application.PublishRevisionInput{EventPublicID: graphEvent})
	if err != nil {
		t.Fatalf("PublishRevision() error = %v", err)
	}

	if after.RevisionID != mapped.Meta.DraftRevisionID {
		t.Errorf("PublishRevision() revision = %q, want the draft revision of the last mapping %q", after.RevisionID, mapped.Meta.DraftRevisionID)
	}

	want := application.ObservationPointMappings{
		RevisionID: after.RevisionID,
		Mappings:   []domain.ObservationPointMapping{routeMapping("cam-1", "e1", 0.75), pointMapping},
	}
	if got := getMappings(after.RevisionID); !reflect.DeepEqual(got, want) {
		t.Errorf("GetObservationPointMappings() = %+v, want %+v", got, want)
	}
}

func TestUnmappedObservationPointLeavesTheDraftAndStaysPublishedUntilTheNextRevision(t *testing.T) {
	_, service, graph := placedGraph(t)

	editing := editingContext()
	mapping := routeMapping("cam-1", "e1", 0.5)

	if _, err := service.MapObservationPoint(editing, application.MapObservationPointInput{EventPublicID: graphEvent, Mapping: mapping}); err != nil {
		t.Fatalf("MapObservationPoint() error = %v", err)
	}

	mapped, err := service.PublishRevision(editing, application.PublishRevisionInput{EventPublicID: graphEvent})
	if err != nil {
		t.Fatalf("PublishRevision() error = %v", err)
	}

	unmap := application.UnmapObservationPointInput{EventPublicID: graphEvent, ObservationPointID: "cam-1"}

	meta, err := service.UnmapObservationPoint(editing, unmap)
	if err != nil {
		t.Fatalf("UnmapObservationPoint() error = %v", err)
	}

	if want := (domain.GraphMeta{EventPublicID: graphEvent, RevisionID: mapped.RevisionID, DraftRevisionID: graph.DraftRevisionID()}); meta != want {
		t.Errorf("UnmapObservationPoint() = %+v, want the draft revision before the mapping existed %+v", meta, want)
	}

	draft, err := service.GetGraph(editing, application.GetGraphInput{EventPublicID: graphEvent})
	if err != nil {
		t.Fatalf("GetGraph() error = %v", err)
	}

	if got := draft.Placements().Mappings; len(got) != 0 {
		t.Errorf("GetGraph() mappings = %+v, want none", got)
	}

	if draft.Meta() != meta {
		t.Errorf("GetGraph() meta = %+v, want %+v", draft.Meta(), meta)
	}

	if _, err := service.UnmapObservationPoint(editing, unmap); !errors.Is(err, repository.ErrObservationPointMappingNotFound) {
		t.Errorf("UnmapObservationPoint() of an unmapped observation point error = %v, want %v", err, repository.ErrObservationPointMappingNotFound)
	}

	assertCurrentMappings := func(want []domain.ObservationPointMapping) {
		t.Helper()

		current, err := service.GetCurrentRevision(context.Background(), application.GetCurrentRevisionInput{EventPublicID: graphEvent})
		if err != nil {
			t.Fatalf("GetCurrentRevision() error = %v", err)
		}

		got, err := service.GetObservationPointMappings(context.Background(), application.GetObservationPointMappingsInput{EventPublicID: graphEvent, RevisionID: current.RevisionID})
		if err != nil {
			t.Fatalf("GetObservationPointMappings() error = %v", err)
		}

		if !reflect.DeepEqual(got.Mappings, want) {
			t.Errorf("GetObservationPointMappings() of the current revision = %+v, want %+v", got.Mappings, want)
		}
	}

	assertCurrentMappings([]domain.ObservationPointMapping{mapping})

	if _, err := service.PublishRevision(editing, application.PublishRevisionInput{EventPublicID: graphEvent}); err != nil {
		t.Fatalf("PublishRevision() error = %v", err)
	}

	assertCurrentMappings([]domain.ObservationPointMapping{})
}

func TestUnmappedElementAcceptsQrLocationsAndCanBeDeleted(t *testing.T) {
	_, service, _ := placedGraph(t)
	ctx := editingContext()

	if _, err := service.MapObservationPoint(ctx, application.MapObservationPointInput{EventPublicID: graphEvent, Mapping: routeMapping("cam-1", "e1", 0.5)}); err != nil {
		t.Fatalf("MapObservationPoint() error = %v", err)
	}

	if _, err := service.UnmapObservationPoint(ctx, application.UnmapObservationPointInput{EventPublicID: graphEvent, ObservationPointID: "cam-1"}); err != nil {
		t.Fatalf("UnmapObservationPoint() error = %v", err)
	}

	added, err := service.AddQrLocation(ctx, application.AddQrLocationInput{
		EventPublicID: graphEvent,
		QrLocation:    domain.QrLocation{Name: "Corridor sign", Kind: "sign", Anchor: domain.GraphAnchor{Kind: domain.AnchorKindRoute, ElementID: "e1"}},
	})
	if err != nil {
		t.Fatalf("AddQrLocation() on the unmapped route error = %v", err)
	}

	if _, err := service.RemoveQrLocation(ctx, application.RemoveQrLocationInput{EventPublicID: graphEvent, QrLocationID: added.QrLocation.ID}); err != nil {
		t.Fatalf("RemoveQrLocation() error = %v", err)
	}

	withoutRoute := domain.GraphDocument{
		Nodes: []domain.Node{{ID: "gate", Type: domain.NodeTypeTransitOnly}, {ID: "hall", Type: domain.NodeTypeGoal}},
		Edges: []domain.Edge{{ID: "e2", SourceNodeID: "gate", TargetNodeID: "hall", Direction: domain.EdgeDirectionBothWays}},
	}
	if _, err := service.SaveGraph(ctx, application.SaveGraphInput{EventPublicID: graphEvent, Document: &withoutRoute}); err != nil {
		t.Errorf("SaveGraph() without the unmapped route error = %v", err)
	}
}

func TestPostgresGraphRepositoryObservationPointMappingsKeepOtherTenantOut(t *testing.T) {
	repo := newTestGraphRepository(t)
	ctx := context.Background()

	owned := saveGraph(t, repo, singleNode("n1")).Ref()
	if err := repo.SaveObservationPointMapping(ctx, owned, routeMapping("cam-1", "e1", 0.5)); err != nil {
		t.Fatalf("SaveObservationPointMapping() error = %v", err)
	}

	intruder := newGraph(t, otherTenant, singleNode("n1")).Ref()
	if err := repo.SaveObservationPointMapping(ctx, intruder, routeMapping("cam-1", "e2", 0.5)); !errors.Is(err, tenantctx.ErrMismatch) {
		t.Errorf("SaveObservationPointMapping() by another tenant error = %v, want %v", err, tenantctx.ErrMismatch)
	}

	if err := repo.RemoveObservationPointMapping(ctx, intruder, "cam-1"); !errors.Is(err, repository.ErrObservationPointMappingNotFound) {
		t.Errorf("RemoveObservationPointMapping() by another tenant error = %v, want %v", err, repository.ErrObservationPointMappingNotFound)
	}

	if got, want := findPlacements(t, repo, owned).Mappings, []domain.ObservationPointMapping{routeMapping("cam-1", "e1", 0.5)}; !reflect.DeepEqual(got, want) {
		t.Errorf("FindPlacements() mappings = %+v, want %+v", got, want)
	}

	if got := findPlacements(t, repo, intruder).Mappings; len(got) != 0 {
		t.Errorf("FindPlacements() mappings for another tenant = %+v, want none", got)
	}
}
