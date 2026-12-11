package db

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// One connection serves many hospitals in turn: none may inherit the one before.
func TestConnectionForgetsTheHospital(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, os.Getenv("TEST_DATABASE_URL")+"&pool_max_conns=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for range 2 {
		id := uuid.New()
		err := d.InTenant(ctx, id, func(tx pgx.Tx) error {
			var got uuid.UUID
			if err := tx.QueryRow(ctx, "SELECT current_tenant_id()").Scan(&got); err != nil {
				return err
			}
			if got != id {
				t.Errorf("inside: %v, want %v", got, id)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		var left *uuid.UUID
		if err := d.app.QueryRow(ctx, "SELECT current_tenant_id()").Scan(&left); err != nil || left != nil {
			t.Fatalf("left behind: %v, %v", left, err)
		}
	}
}
