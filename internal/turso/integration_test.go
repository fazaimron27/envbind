//go:build integration

package turso

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestLiveTurso(t *testing.T) {
	if os.Getenv("ENVBIND_INTEGRATION_TURSO") == "" {
		t.Skip("set ENVBIND_INTEGRATION_TURSO=1 plus TURSO_DATABASE_URL/TURSO_AUTH_TOKEN (dedicated test database) to run")
	}
	cfg, err := ResolveConfig(os.Getenv)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	c := NewClient(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.EnsureSchema(ctx); err != nil {
		t.Fatalf("schema: %v", err)
	}
	id := fmt.Sprintf("integration-%d", time.Now().UnixNano())
	row := Row{ID: id, Payload: "envbind1:integration-test", UpdatedAt: time.Now().UnixMilli(), DeviceID: "integration", Deleted: false}
	if err := c.UpsertRows(ctx, []Row{row}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	t.Cleanup(func() { _ = c.DeleteRows(context.Background(), []string{id}) })
	rows, err := c.FetchRows(ctx)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.ID == id && r.Payload == row.Payload {
			found = true
		}
	}
	if !found {
		t.Fatalf("row %s not found after upsert", id)
	}
	if err := c.DeleteRows(ctx, []string{id}); err != nil {
		t.Fatalf("delete: %v", err)
	}
}
