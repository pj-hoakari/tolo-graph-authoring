package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	connectrpc "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/pj-hoakari/internal-jwt-handling/jwtgen"

	tenantv1 "github.com/pj-hoakari/tolo-tenant-management/gen/tolo/tenant/v1"
	"github.com/pj-hoakari/tolo-tenant-management/gen/tolo/tenant/v1/tenantv1connect"

	connectinfra "github.com/pj-hoakari/tolo-graph-authoring/internal/infra/connect"
)

const (
	tenantPublicID = "0123456789abcdef"
	eventPublicID  = "fedcba9876543210"
)

func main() {
	mux, err := newMux()
	if err != nil {
		slog.Error("build handler failed", "error", err)
		os.Exit(1)
	}

	server := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	slog.Info("mockdeps listening", "addr", server.Addr)

	if err := server.ListenAndServe(); err != nil {
		slog.Error("mockdeps failed", "error", err)
		os.Exit(1)
	}
}

func newMux() (*http.ServeMux, error) {
	mux, err := jwtgen.NewServeMux(jwtgen.Config{
		Issuer:         connectinfra.DefaultInternalJWTIssuer,
		Audience:       connectinfra.DefaultInternalJWTAudience,
		TokenUse:       "",
		TenantPublicID: "",
		EventPublicID:  "",
		Scope:          "",
		OriginSub:      "",
		Txn:            "",
		Subject:        "",
		KeyID:          "",
		TTL:            10 * time.Minute,
	})
	if err != nil {
		return nil, err
	}

	server := connectrpc.NewServer()
	tenantv1connect.RegisterTenantServiceHandler(server, tenantService{
		UnimplementedTenantServiceHandler: tenantv1connect.UnimplementedTenantServiceHandler{},
	})
	connecthttp.Mount(mux, server)

	return mux, nil
}

type tenantService struct {
	tenantv1connect.UnimplementedTenantServiceHandler
}

func (tenantService) GetEvent(
	_ context.Context, req *tenantv1.GetEventRequest,
) (*tenantv1.GetEventResponse, error) {
	if req.GetEventId() != eventPublicID {
		return nil, connectrpc.NewError(connectrpc.CodeNotFound, "")
	}

	return &tenantv1.GetEventResponse{Event: &tenantv1.Event{
		EventId:   eventPublicID,
		TenantId:  tenantPublicID,
		Name:      "Development Event",
		Status:    tenantv1.EventStatus_EVENT_STATUS_OPEN,
		VenueName: "",
		StartsAt:  nil,
		EndsAt:    nil,
	}}, nil
}
