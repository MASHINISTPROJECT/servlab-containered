package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCompleteSetupStoresSettingsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "first-run.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close db: %v", err)
		}
	}()

	const token = "a-user-created-token-with-at-least-24-chars"
	if err := db.CompleteSetup(context.Background(), token, "Home Lab"); err != nil {
		t.Fatalf("complete setup: %v", err)
	}
	gotToken, err := db.GetAPIToken(context.Background())
	if err != nil || gotToken != token {
		t.Fatalf("saved token = %q, error = %v", gotToken, err)
	}
	gotName, err := db.GetProjectName(context.Background())
	if err != nil || gotName != "Home Lab" {
		t.Fatalf("project name = %q, error = %v", gotName, err)
	}
	if err := db.CompleteSetup(context.Background(), "another-valid-token-which-is-over-24", "Changed"); !errors.Is(err, ErrAlreadySetup) {
		t.Fatalf("second setup error = %v, want ErrAlreadySetup", err)
	}
}

func TestCompleteSetupDefaultsProjectName(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "first-run.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close db: %v", err)
		}
	}()
	if err := db.CompleteSetup(context.Background(), "a-user-created-token-with-at-least-24-chars", " "); err != nil {
		t.Fatalf("complete setup with default project name: %v", err)
	}
	got, err := db.GetProjectName(context.Background())
	if err != nil || got != DefaultProjectName {
		t.Fatalf("project name = %q, error = %v", got, err)
	}
}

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
