package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestEnvBackupPersistsWithoutEnvironmentValues(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "servlab.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	want := EnvBackup{
		CurrentContainerID: "current-id",
		BackupContainerID:  "previous-id",
		BackupImage:        "localhost/servlab-env-backup:previous-id-tag",
		BackupName:         "servlab-env-backup-web-tag",
		OriginalName:       "web",
		WasRunning:         true,
		WasPaused:          false,
		CreatedAt:          time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
	}
	if err := db.SaveEnvBackup(ctx, want); err != nil {
		t.Fatalf("save backup: %v", err)
	}
	got, exists, err := db.GetEnvBackup(ctx, "current-id")
	if err != nil || !exists {
		t.Fatalf("get backup: exists=%v err=%v", exists, err)
	}
	if got != want {
		t.Fatalf("backup = %#v, want %#v", got, want)
	}
	if err := db.DeleteEnvBackup(ctx, "current-id"); err != nil {
		t.Fatalf("delete backup: %v", err)
	}
	if _, exists, err := db.GetEnvBackup(ctx, "current-id"); err != nil || exists {
		t.Fatalf("backup remains after delete: exists=%v err=%v", exists, err)
	}
}
