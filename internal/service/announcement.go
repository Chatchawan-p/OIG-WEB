package service

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/platform/id"
	"github.com/oig-police/oig-web/internal/repository"
)

const (
	maxAnnouncementImages = MaxAnnouncementImages
	maxImageURLLength     = 2048
)

// MaxAnnouncementImages is how many images (links and uploads together) one announcement may carry.
const MaxAnnouncementImages = 10

type AnnouncementCommand struct {
	Title     string
	Content   string
	ImageURLs []string
	// Images are uploaded files; links and files together may not exceed maxAnnouncementImages.
	Images []EvidenceUpload
}

func validateAnnouncement(command AnnouncementCommand) (AnnouncementCommand, error) {
	validation := &apperror.ValidationError{}
	var err error
	if command.Title, err = trimLimited(command.Title, 200); err != nil || command.Title == "" {
		validation.Add("title", "is required and must not exceed 200 characters")
	}
	if command.Content, err = trimLimited(command.Content, 5000); err != nil {
		validation.Add("content", err.Error())
	}
	images := uniqueStrings(command.ImageURLs)
	if len(images)+len(command.Images) > maxAnnouncementImages {
		validation.Add("imageUrls", "links and uploaded images together must not exceed 10")
	}
	for i, raw := range images {
		parsed, parseErr := url.Parse(raw)
		// Only absolute http(s) URLs are accepted so javascript: and data: URLs can
		// never reach a client that renders them.
		if parseErr != nil || len(raw) > maxImageURLLength || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
			validation.Add(fmt.Sprintf("imageUrls[%d]", i), "must be an absolute http or https URL up to 2048 characters")
		}
	}
	command.ImageURLs = images
	return command, validation.OrNil()
}

func (s *AdminService) ListAnnouncements(ctx context.Context, actor model.User, page repository.Page) ([]model.Announcement, int64, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.ReadAnnouncements) {
		return nil, 0, apperror.ErrForbidden
	}
	return s.announcements.ListAnnouncements(ctx, page)
}

// CreateAnnouncement publishes an announcement. Author identity and role come from
// the authenticated actor, never from the request.
func (s *AdminService) CreateAnnouncement(ctx context.Context, actor model.User, command AnnouncementCommand) (model.Announcement, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.WriteAnnouncements) {
		return model.Announcement{}, apperror.ErrForbidden
	}
	command, err := validateAnnouncement(command)
	if err != nil {
		return model.Announcement{}, err
	}
	if len(command.Images) > 0 && s.images == nil {
		return model.Announcement{}, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "images", Message: "image upload is not available"}}}
	}
	announcementID, err := id.New("ann")
	if err != nil {
		return model.Announcement{}, err
	}
	var stored []model.EvidenceFile
	keep := false
	defer func() {
		if !keep {
			for _, file := range stored {
				_ = s.images.Delete(context.Background(), file.Path)
			}
		}
	}()
	for _, upload := range command.Images {
		saved, err := s.images.Save(ctx, upload.Name, upload.Reader)
		if err != nil {
			return model.Announcement{}, err
		}
		stored = append(stored, model.EvidenceFile{ID: saved.ID, Path: saved.Path, Type: saved.ContentType, Name: saved.OriginalName})
	}
	now := s.now()
	item := model.Announcement{
		AnnouncementID: announcementID, Title: command.Title, Content: command.Content, ImageURLs: command.ImageURLs, Images: stored,
		AuthorID: actor.UserID, AuthorName: strings.TrimSpace(actor.DisplayName), AuthorRole: actor.Role, CreatedAt: now,
	}
	audit, err := newAudit(actor, "announcement.created", "announcement", announcementID, fmt.Sprintf("สร้างประกาศหัวข้อ: %s (%d รูปภาพ)", item.Title, len(item.ImageURLs)+len(item.Images)), now)
	if err != nil {
		return model.Announcement{}, err
	}
	if err := s.announcements.CreateAnnouncementWithAudit(ctx, item, audit); err != nil {
		return model.Announcement{}, err
	}
	keep = true
	return item, nil
}

func (s *AdminService) DeleteAnnouncement(ctx context.Context, actor model.User, announcementID string) error {
	if !s.policy.Allows(ctx, actor.Role, authz.WriteAnnouncements) {
		return apperror.ErrForbidden
	}
	audit, err := newAudit(actor, "announcement.deleted", "announcement", announcementID, "ลบประกาศ (ID: "+announcementID+")", s.now())
	if err != nil {
		return err
	}
	removed, err := s.announcements.DeleteAnnouncementWithAudit(ctx, announcementID, audit)
	if err != nil {
		return err
	}
	// The announcement is gone; its uploaded files are removed on a best-effort basis.
	if s.images != nil {
		for _, file := range removed.Images {
			_ = s.images.Delete(context.Background(), file.Path)
		}
	}
	return nil
}

// AnnouncementImage returns one uploaded announcement image to anyone who may read announcements.
func (s *AdminService) AnnouncementImage(ctx context.Context, actor model.User, imageID string) (io.ReadCloser, string, string, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.ReadAnnouncements) {
		return nil, "", "", apperror.ErrForbidden
	}
	if s.images == nil {
		return nil, "", "", apperror.ErrNotFound
	}
	item, err := s.announcements.FindAnnouncementByImageID(ctx, imageID)
	if err != nil {
		return nil, "", "", err
	}
	for _, file := range item.Images {
		if file.ID != imageID {
			continue
		}
		reader, err := s.images.Open(ctx, file.Path)
		if err != nil {
			return nil, "", "", err
		}
		return reader, file.Type, file.Name, nil
	}
	return nil, "", "", apperror.ErrNotFound
}
