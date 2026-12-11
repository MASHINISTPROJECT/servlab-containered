package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAPITokenPersistsAndDatabaseIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "servlab.db")
	ctx := context.Background()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if _, err := db.GetAPIToken(ctx); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("expected missing token, got %v", err)
	}
	const want = "test-bearer-token"
	if err := db.SaveAPIToken(ctx, want); err != nil {
		t.Fatalf("save token: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat db file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("database file mode = %04o, want 0600", got)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close reopened db: %v", err)
		}
	}()
	got, err := db.GetAPIToken(ctx)
	if err != nil {
		t.Fatalf("read persisted token: %v", err)
	}
	if got != want {
		t.Fatalf("token = %q, want %q", got, want)
	}
}
