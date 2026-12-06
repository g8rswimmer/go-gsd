package store

import (
	"context"
	"os"
	"testing"
)

// Integration test: runs against a real Postgres when GSD_TEST_DATABASE_URL is set
// (CI and `make test-integration` set it); skipped otherwise.
func TestMigrateAndEnsureOrg(t *testing.T) {
	url := os.Getenv("GSD_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("GSD_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()

	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Migrate twice: the second run must be a no-op.
	for i := 0; i < 2; i++ {
		if err := s.Migrate(ctx); err != nil {
			t.Fatalf("migrate run %d: %v", i+1, err)
		}
	}

	first, err := s.EnsureOrg(ctx, "test-org", "Test Org")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.EnsureOrg(ctx, "test-org", "Test Org")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("EnsureOrg not idempotent: %d != %d", first, second)
	}
}
