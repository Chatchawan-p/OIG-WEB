package evidence

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/oig-police/oig-web/internal/apperror"
)

// fakeDrive imitates the three Drive v3 calls the store uses. It is a test double, not Google.
type fakeDrive struct {
	mu      sync.Mutex
	files   map[string][]byte
	parents map[string][]string
	next    int
}

func newFakeDrive(t *testing.T) (*fakeDrive, *Drive) {
	t.Helper()
	fake := &fakeDrive{files: map[string][]byte{}, parents: map[string][]string{}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, &Drive{client: server.Client(), folderID: "folderFolder1", maxBytes: 1024, apiBase: server.URL + "/drive/v3", uploadURL: server.URL + "/upload/drive/v3"}
}

func (f *fakeDrive) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/upload/drive/v3/files"):
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		reader := multipart.NewReader(r.Body, params["boundary"])
		meta, _ := reader.NextPart()
		metaBytes, _ := io.ReadAll(meta)
		data, _ := reader.NextPart()
		content, _ := io.ReadAll(data)
		f.next++
		id := "driveFile" + strings.Repeat("x", 5) + string(rune('A'+f.next))
		f.files[id] = content
		if bytes.Contains(metaBytes, []byte("folderFolder1")) {
			f.parents[id] = []string{"folderFolder1"}
		}
		_, _ = w.Write([]byte(`{"id":"` + id + `"}`))
	case r.Method == http.MethodGet && r.URL.Query().Get("alt") == "media":
		content, ok := f.files[strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(content)
	case r.Method == http.MethodGet:
		_, _ = w.Write([]byte(`{"id":"folderFolder1","mimeType":"application/vnd.google-apps.folder"}`))
	case r.Method == http.MethodDelete:
		id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
		if _, ok := f.files[id]; !ok {
			http.NotFound(w, r)
			return
		}
		delete(f.files, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "unexpected", http.StatusBadRequest)
	}
}

func TestDriveStoresReadsAndDeletesImagesInTheFolder(t *testing.T) {
	fake, drive := newFakeDrive(t)
	if err := drive.Check(context.Background()); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	stored, err := drive.Save(context.Background(), "../proof.png", bytes.NewReader(tinyPNG))
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if !strings.HasPrefix(stored.Path, DrivePrefix) || stored.ContentType != "image/png" || stored.OriginalName != "proof.png" {
		t.Fatalf("unexpected stored file: %#v", stored)
	}
	if got := fake.parents[strings.TrimPrefix(stored.Path, DrivePrefix)]; len(got) != 1 {
		t.Fatalf("the file must be created inside the configured folder, parents = %v", got)
	}
	reader, err := drive.Open(context.Background(), stored.Path)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(reader)
	reader.Close()
	if !bytes.Equal(data, tinyPNG) {
		t.Fatal("downloaded data differs")
	}
	if err := drive.Delete(context.Background(), stored.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := drive.Open(context.Background(), stored.Path); !errors.Is(err, apperror.ErrNotFound) {
		t.Fatalf("Open() after delete = %v, want not found", err)
	}
	if err := drive.Delete(context.Background(), stored.Path); err != nil {
		t.Fatalf("deleting a missing file must succeed, got %v", err)
	}
}

func TestDriveRejectsBadImagesBeforeCallingGoogle(t *testing.T) {
	fake, drive := newFakeDrive(t)
	for name, data := range map[string][]byte{"type": []byte("plain text"), "size": append(append([]byte{}, tinyPNG...), make([]byte, 2000)...)} {
		_, err := drive.Save(context.Background(), "file", bytes.NewReader(data))
		var validation *apperror.ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("%s: Save() error = %v, want validation error", name, err)
		}
	}
	if len(fake.files) != 0 {
		t.Fatal("rejected images must never be uploaded")
	}
}

func TestDriveRefusesPathsThatAreNotDriveFileIDs(t *testing.T) {
	_, drive := newFakeDrive(t)
	for _, path := range []string{"/etc/passwd", "gdrive:", "gdrive:../../etc", "gdrive:a/b", "evd_1.png"} {
		if _, err := drive.Open(context.Background(), path); !errors.Is(err, apperror.ErrNotFound) {
			t.Errorf("Open(%q) = %v, want not found", path, err)
		}
	}
}

func TestRoutedKeepsOldLocalFilesReadableAfterSwitchingToDrive(t *testing.T) {
	local, err := NewLocal(t.TempDir(), 1024)
	if err != nil {
		t.Fatal(err)
	}
	old, err := local.Save(context.Background(), "old.png", bytes.NewReader(tinyPNG))
	if err != nil {
		t.Fatal(err)
	}
	_, drive := newFakeDrive(t)
	routed := Routed{Primary: drive, Drive: drive, Local: local}

	fresh, err := routed.Save(context.Background(), "new.png", bytes.NewReader(tinyPNG))
	if err != nil || !strings.HasPrefix(fresh.Path, DrivePrefix) {
		t.Fatalf("new evidence must go to Drive, got %#v err=%v", fresh, err)
	}
	for _, path := range []string{old.Path, fresh.Path} {
		reader, err := routed.Open(context.Background(), path)
		if err != nil {
			t.Fatalf("Open(%q) error = %v", path, err)
		}
		reader.Close()
	}
	if _, err := (Routed{Primary: local, Local: local}).Open(context.Background(), fresh.Path); err == nil {
		t.Fatal("a Drive path must not be silently read from the local disk when Drive is off")
	}
}

func TestDriveFailureNamesGoogleReasonWithoutLeakingAnythingElse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"Insufficient permissions for the specified parent.","errors":[{"reason":"insufficientParentPermissions"}]}}`))
	}))
	defer server.Close()
	drive := &Drive{client: server.Client(), folderID: "folderFolder1", maxBytes: 1024, apiBase: server.URL, uploadURL: server.URL}
	_, err := drive.Save(context.Background(), "a.png", bytes.NewReader(tinyPNG))
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") || !strings.Contains(err.Error(), "insufficientParentPermissions") {
		t.Fatalf("Save() error = %v, want the status and Google's reason", err)
	}
}
