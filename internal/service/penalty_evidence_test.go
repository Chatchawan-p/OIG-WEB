package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/evidence"
)

func upload(name string, data []byte) EvidenceUpload {
	return EvidenceUpload{Name: name, Reader: bytes.NewReader(data)}
}

func penaltyWith(evidence ...EvidenceUpload) PenaltyCommand {
	return PenaltyCommand{PoliceID: "P-001", ActionTypeIDs: []string{"PT001"}, Reason: "Reason", DurationType: "permanent", Evidence: evidence}
}

func TestPenaltyKeepsEveryAttachedImageAndServesEachOne(t *testing.T) {
	service, _ := penaltyFixture(t)
	created, err := service.Create(context.Background(), ownerUser(), penaltyWith(upload("a.png", testPNG), upload("b.png", testPNG), upload("c.png", testPNG)))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	files := created.Penalty.EvidenceFiles()
	if len(files) != 3 {
		t.Fatalf("stored %d images, want 3", len(files))
	}
	seen := map[string]bool{}
	for index, file := range files {
		if file.ID == "" || seen[file.ID] {
			t.Fatalf("image %d has a missing or repeated ID %q", index, file.ID)
		}
		seen[file.ID] = true
		reader, contentType, name, err := service.Evidence(context.Background(), ownerUser(), file.ID)
		if err != nil {
			t.Fatalf("Evidence(%s) error = %v", file.ID, err)
		}
		data, _ := io.ReadAll(reader)
		reader.Close()
		if !bytes.Equal(data, testPNG) || contentType != "image/png" || name != []string{"a.png", "b.png", "c.png"}[index] {
			t.Fatalf("image %d came back as %q %q", index, contentType, name)
		}
	}
}

func TestPenaltyNeedsBetweenOneAndTenImages(t *testing.T) {
	service, store := penaltyFixture(t)
	var validation *apperror.ValidationError
	if _, err := service.Create(context.Background(), ownerUser(), penaltyWith()); !errors.As(err, &validation) {
		t.Fatalf("no image: error = %v, want validation error", err)
	}
	many := make([]EvidenceUpload, MaxEvidenceFiles+1)
	for i := range many {
		many[i] = upload("x.png", testPNG)
	}
	if _, err := service.Create(context.Background(), ownerUser(), penaltyWith(many...)); !errors.As(err, &validation) {
		t.Fatalf("too many images: error = %v, want validation error", err)
	}
	if len(store.Penalties) != 0 {
		t.Fatal("a refused request must not create a penalty")
	}
	if _, err := service.Create(context.Background(), ownerUser(), penaltyWith(many[:MaxEvidenceFiles]...)); err != nil {
		t.Fatalf("exactly %d images must be accepted, got %v", MaxEvidenceFiles, err)
	}
}

func TestOneBadImageStopsThePenaltyAndRemovesTheOthers(t *testing.T) {
	_, store := penaltyFixture(t)
	dir := t.TempDir()
	disk, err := evidence.NewLocal(dir, 1024)
	if err != nil {
		t.Fatal(err)
	}
	service := NewPenaltyService(store, disk, authz.New(), fixedTime)
	_, err = service.Create(context.Background(), ownerUser(), penaltyWith(upload("ok.png", testPNG), upload("bad.txt", []byte("not an image"))))
	var validation *apperror.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("error = %v, want validation error", err)
	}
	if len(store.Penalties) != 0 {
		t.Fatal("no penalty may be recorded when an image is refused")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("the image saved before the refusal must be removed, %d file(s) left", len(left))
	}
}

func TestEvidenceOfAnOlderSingleImagePenaltyStillWorks(t *testing.T) {
	service, store := penaltyFixture(t)
	created, err := service.Create(context.Background(), ownerUser(), penaltyWith(upload("a.png", testPNG)))
	if err != nil {
		t.Fatal(err)
	}
	file := created.Penalty.EvidenceFiles()[0]
	// Rewrite the record the way penalties were stored before several images were allowed.
	legacy := created.Penalty
	legacy.Evidence = nil
	legacy.EvidenceID, legacy.EvidencePath, legacy.EvidenceType, legacy.EvidenceName = file.ID, file.Path, file.Type, file.Name
	store.Penalties[legacy.PenaltyID] = legacy

	if got := legacy.EvidenceFiles(); len(got) != 1 || got[0].ID != file.ID {
		t.Fatalf("EvidenceFiles() = %#v", got)
	}
	reader, _, _, err := service.Evidence(context.Background(), ownerUser(), file.ID)
	if err != nil {
		t.Fatalf("Evidence() error = %v", err)
	}
	reader.Close()
	if _, _, _, err := service.Evidence(context.Background(), ownerUser(), "evd_missing"); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("unknown evidence: error = %v, want not found", err)
	}
}
