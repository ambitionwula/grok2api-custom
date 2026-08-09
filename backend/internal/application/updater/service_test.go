package updater

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUnavailableWithoutManagedDirectory(t *testing.T) {
	service := NewService("")
	if status := service.Status(); status.Available || status.State != StateUnavailable {
		t.Fatalf("status = %#v", status)
	}
	if _, err := service.Request(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v", err)
	}
}

func TestRequestCreatesQueueMarkerAndStatus(t *testing.T) {
	directory := t.TempDir()
	service := NewService(directory)
	now := time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }

	status, err := service.Request(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !status.Available || status.State != StateQueued || status.RequestedAt == nil || !status.RequestedAt.Equal(now) {
		t.Fatalf("status = %#v", status)
	}
	if _, err := os.Stat(filepath.Join(directory, "request")); err != nil {
		t.Fatal(err)
	}
	loaded := service.Status()
	if loaded.State != StateQueued || loaded.RequestedAt == nil || !loaded.RequestedAt.Equal(now) {
		t.Fatalf("loaded = %#v", loaded)
	}
	if _, err := service.Request(context.Background()); !errors.Is(err, ErrInProgress) {
		t.Fatalf("second request error = %v", err)
	}
}

func TestStatusReadsHostUpdaterResult(t *testing.T) {
	directory := t.TempDir()
	completedAt := "2026-08-09T12:05:00Z"
	content := "state=succeeded\ncompletedAt=" + completedAt + "\ncurrentRevision=abc123\ntargetRevision=def456\nmessage=更新完成\n"
	if err := os.WriteFile(filepath.Join(directory, "status"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	status := NewService(directory).Status()
	if !status.Available || status.State != StateSucceeded || status.CompletedAt == nil || status.CurrentRevision != "abc123" || status.TargetRevision != "def456" || status.Message != "更新完成" {
		t.Fatalf("status = %#v", status)
	}
}
