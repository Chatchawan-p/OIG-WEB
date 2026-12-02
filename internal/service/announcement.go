package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/platform/id"
	"github.com/oig-police/oig-web/internal/repository"
)

const (
	maxAnnouncementImages = 10
	maxImageURLLength     = 2048
)

type AnnouncementCommand struct {
	Title     string
	Content   string
	ImageURLs []string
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
	if len(images) > maxAnnouncementImages {
		validation.Add("imageUrls", "must contain at most 10 images")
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
	announcementID, err := id.New("ann")
	if err != nil {
		return model.Announcement{}, err
	}
	now := s.now()
	item := model.Announcement{
		AnnouncementID: announcementID, Title: command.Title, Content: command.Content, ImageURLs: command.ImageURLs,
		AuthorID: actor.UserID, AuthorName: strings.TrimSpace(actor.DisplayName), AuthorRole: actor.Role, CreatedAt: now,
	}
	audit, err := newAudit(actor, "announcement.created", "announcement", announcementID, fmt.Sprintf("สร้างประกาศหัวข้อ: %s (%d รูปภาพ)", item.Title, len(item.ImageURLs)), now)
	if err != nil {
		return model.Announcement{}, err
	}
	if err := s.announcements.CreateAnnouncementWithAudit(ctx, item, audit); err != nil {
		return model.Announcement{}, err
	}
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
	return s.announcements.DeleteAnnouncementWithAudit(ctx, announcementID, audit)
}
