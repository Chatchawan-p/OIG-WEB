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
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
)

func announcementImageFixture(t *testing.T) (*AdminService, *memory.Store, string) {
	t.Helper()
	dir := t.TempDir()
	disk, err := evidence.NewLocal(dir, 1024)
	if err != nil {
		t.Fatal(err)
	}
	store := memory.New()
	return NewAdminService(store, authz.New(), fixedTime).WithImageStorage(disk), store, dir
}

var announcementOwner = model.User{UserID: "usr_owner", DisplayName: "Inspector", Role: model.RoleOwner}

func TestAnnouncementKeepsUploadedImagesAndLinksTogether(t *testing.T) {
	service, _, _ := announcementImageFixture(t)
	item, err := service.CreateAnnouncement(context.Background(), announcementOwner, AnnouncementCommand{
		Title: "News", ImageURLs: []string{"https://example.com/a.png"},
		Images: []EvidenceUpload{upload("one.png", testPNG), upload("two.png", testPNG)},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if len(item.Images) != 2 || len(item.ImageURLs) != 1 {
		t.Fatalf("stored %d files and %d links, want 2 and 1", len(item.Images), len(item.ImageURLs))
	}
	// Anyone who may read announcements (here an Admin, not the author) may open their images.
	guest := model.User{UserID: "usr_admin", Role: model.RoleAdmin}
	reader, contentType, _, err := service.AnnouncementImage(context.Background(), guest, item.Images[1].ID)
	if err != nil {
		t.Fatalf("AnnouncementImage() error = %v", err)
	}
	data, _ := io.ReadAll(reader)
	reader.Close()
	if !bytes.Equal(data, testPNG) || contentType != "image/png" {
		t.Fatalf("image came back as %q (%d bytes)", contentType, len(data))
	}
	if _, _, _, err := service.AnnouncementImage(context.Background(), guest, "evd_missing"); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("unknown image: error = %v, want not found", err)
	}
}

func TestAnnouncementImagesAreLimitedAndValidatedBeforeAnythingIsKept(t *testing.T) {
	service, store, dir := announcementImageFixture(t)
	var validation *apperror.ValidationError

	many := make([]EvidenceUpload, 6)
	for i := range many {
		many[i] = upload("x.png", testPNG)
	}
	links := []string{"https://example.com/1.png", "https://example.com/2.png", "https://example.com/3.png", "https://example.com/4.png", "https://example.com/5.png"}
	if _, err := service.CreateAnnouncement(context.Background(), announcementOwner, AnnouncementCommand{Title: "News", ImageURLs: links, Images: many}); !errors.As(err, &validation) {
		t.Fatalf("11 images in total: error = %v, want validation error", err)
	}

	_, err := service.CreateAnnouncement(context.Background(), announcementOwner, AnnouncementCommand{Title: "News", Images: []EvidenceUpload{upload("ok.png", testPNG), upload("bad.txt", []byte("not an image"))}})
	if !errors.As(err, &validation) {
		t.Fatalf("a non-image: error = %v, want validation error", err)
	}
	if len(store.News) != 0 {
		t.Fatal("a refused request must not publish an announcement")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("the image saved before the refusal must be removed, %d file(s) left", len(left))
	}
}

func TestDeletingAnAnnouncementRemovesItsUploadedImages(t *testing.T) {
	service, _, dir := announcementImageFixture(t)
	item, err := service.CreateAnnouncement(context.Background(), announcementOwner, AnnouncementCommand{Title: "News", Images: []EvidenceUpload{upload("a.png", testPNG)}})
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("%d file(s) stored, want 1", len(left))
	}
	if err := service.DeleteAnnouncement(context.Background(), announcementOwner, item.AnnouncementID); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("deleting the announcement left %d file(s)", len(left))
	}
}

func TestAnnouncementUploadsAreRefusedWhenNoStorageIsConfigured(t *testing.T) {
	service, _ := announcementFixture()
	var validation *apperror.ValidationError
	if _, err := service.CreateAnnouncement(context.Background(), announcementOwner, AnnouncementCommand{Title: "News", Images: []EvidenceUpload{upload("a.png", testPNG)}}); !errors.As(err, &validation) {
		t.Fatalf("error = %v, want validation error", err)
	}
}
