package evidence

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/platform/id"
)

// DrivePrefix marks a stored path that points at a Google Drive file rather than a local one.
const DrivePrefix = "gdrive:"

const (
	driveAPI       = "https://www.googleapis.com/drive/v3"
	driveUploadAPI = "https://www.googleapis.com/upload/drive/v3"
	googleTokenURL = "https://oauth2.googleapis.com/token"
)

var driveFileID = regexp.MustCompile(`^[A-Za-z0-9_-]{10,200}$`)

// DriveConfig describes the Google account whose Drive holds the evidence. The refresh token belongs to
// that account, so uploads count against its storage and land in a folder it owns. A service account would
// not work for a personal Drive, because it has no storage quota of its own.
type DriveConfig struct {
	FolderID     string
	ClientID     string
	ClientSecret string
	RefreshToken string
}

// driveFailure describes a non-success answer from Google. It carries the HTTP status and Google's own
// reason (for example notFound or storageQuotaExceeded), which never contains credentials, so the server
// log can say what to fix.
func driveFailure(action string, response *http.Response) error {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(response.Body, 1<<14)).Decode(&body)
	reason := ""
	if len(body.Error.Errors) > 0 {
		reason = body.Error.Errors[0].Reason
	}
	return fmt.Errorf("%s: HTTP %d %s %s", action, response.StatusCode, reason, body.Error.Message)
}

// Drive stores evidence as private files in one Google Drive folder. Files are never shared: the API
// downloads them with its own credentials and applies its own authorization before serving them.
type Drive struct {
	client    *http.Client
	folderID  string
	maxBytes  int64
	apiBase   string
	uploadURL string
}

func NewDrive(cfg DriveConfig, maxBytes int64) (*Drive, error) {
	if cfg.FolderID == "" || cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.RefreshToken == "" {
		return nil, errors.New("google drive needs a folder ID, client ID, client secret and refresh token")
	}
	oauth := oauth2.Config{
		ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret,
		Endpoint: oauth2.Endpoint{TokenURL: googleTokenURL},
	}
	source := oauth.TokenSource(context.Background(), &oauth2.Token{RefreshToken: cfg.RefreshToken})
	return &Drive{
		client:   &http.Client{Transport: &oauth2.Transport{Source: oauth2.ReuseTokenSource(nil, source)}, Timeout: 90 * time.Second},
		folderID: cfg.FolderID, maxBytes: maxBytes, apiBase: driveAPI, uploadURL: driveUploadAPI,
	}, nil
}

// Check confirms the folder is reachable with the configured credentials.
func (d *Drive) Check(ctx context.Context) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, d.apiBase+"/files/"+url.PathEscape(d.folderID)+"?fields=id,mimeType", nil)
	if err != nil {
		return err
	}
	response, err := d.client.Do(request)
	if err != nil {
		return fmt.Errorf("google drive folder check: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return driveFailure("google drive folder check", response)
	}
	var folder struct {
		MimeType string `json:"mimeType"`
	}
	if err := json.NewDecoder(response.Body).Decode(&folder); err != nil {
		return fmt.Errorf("google drive folder check: %w", err)
	}
	if folder.MimeType != "application/vnd.google-apps.folder" {
		return errors.New("google drive folder check: the configured ID is not a folder")
	}
	return nil
}

func (d *Drive) Save(ctx context.Context, originalName string, reader io.Reader) (File, error) {
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	data, contentType, extension, err := inspect(reader, d.maxBytes)
	if err != nil {
		return File{}, err
	}
	evidenceID, err := id.New("evd")
	if err != nil {
		return File{}, err
	}
	metadata, err := json.Marshal(map[string]any{"name": evidenceID + extension, "parents": []string{d.folderID}, "mimeType": contentType})
	if err != nil {
		return File{}, err
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	metaPart, _ := form.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=UTF-8"}})
	_, _ = metaPart.Write(metadata)
	dataPart, _ := form.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType}})
	_, _ = dataPart.Write(data)
	if err := form.Close(); err != nil {
		return File{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, d.uploadURL+"/files?uploadType=multipart&fields=id", &body)
	if err != nil {
		return File{}, err
	}
	request.Header.Set("Content-Type", "multipart/related; boundary="+form.Boundary())
	response, err := d.client.Do(request)
	if err != nil {
		return File{}, fmt.Errorf("upload evidence to google drive: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return File{}, driveFailure("upload evidence to google drive", response)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(&created); err != nil || !driveFileID.MatchString(created.ID) {
		return File{}, errors.New("upload evidence to google drive: unexpected response")
	}
	return File{ID: evidenceID, Path: DrivePrefix + created.ID, ContentType: contentType, OriginalName: filepath.Base(originalName)}, nil
}

func (d *Drive) fileID(path string) (string, bool) {
	fileID := strings.TrimPrefix(path, DrivePrefix)
	return fileID, strings.HasPrefix(path, DrivePrefix) && driveFileID.MatchString(fileID)
}

func (d *Drive) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	fileID, ok := d.fileID(path)
	if !ok {
		return nil, apperror.ErrNotFound
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, d.apiBase+"/files/"+url.PathEscape(fileID)+"?alt=media", nil)
	if err != nil {
		return nil, err
	}
	response, err := d.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("download evidence from google drive: %w", err)
	}
	switch response.StatusCode {
	case http.StatusOK:
		return response.Body, nil
	case http.StatusNotFound:
		response.Body.Close()
		return nil, apperror.ErrNotFound
	default:
		defer response.Body.Close()
		return nil, driveFailure("download evidence from google drive", response)
	}
}

func (d *Drive) Delete(ctx context.Context, path string) error {
	fileID, ok := d.fileID(path)
	if !ok {
		return apperror.ErrNotFound
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, d.apiBase+"/files/"+url.PathEscape(fileID), nil)
	if err != nil {
		return err
	}
	response, err := d.client.Do(request)
	if err != nil {
		return fmt.Errorf("delete evidence from google drive: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusNoContent || response.StatusCode == http.StatusOK {
		return nil
	}
	return driveFailure("delete evidence from google drive", response)
}

// Routed saves new evidence to the primary store and opens or deletes each file where it was saved,
// so penalties recorded on the local disk before Google Drive was enabled keep working.
type Routed struct {
	Primary Storage
	Drive   Storage
	Local   Storage
}

func (r Routed) Save(ctx context.Context, name string, reader io.Reader) (File, error) {
	return r.Primary.Save(ctx, name, reader)
}

func (r Routed) pick(path string) (Storage, error) {
	if strings.HasPrefix(path, DrivePrefix) {
		if r.Drive == nil {
			return nil, errors.New("evidence is stored on google drive, which is not configured")
		}
		return r.Drive, nil
	}
	return r.Local, nil
}

func (r Routed) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	store, err := r.pick(path)
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, path)
}

func (r Routed) Delete(ctx context.Context, path string) error {
	store, err := r.pick(path)
	if err != nil {
		return err
	}
	return store.Delete(ctx, path)
}
