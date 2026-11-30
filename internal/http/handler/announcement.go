package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/oig-police/oig-web/internal/dto"
	appmiddleware "github.com/oig-police/oig-web/internal/http/middleware"
	"github.com/oig-police/oig-web/internal/http/response"
	"github.com/oig-police/oig-web/internal/service"
)

// ListAnnouncements godoc
// @Summary List announcements newest first
// @Tags Announcements
// @Security BearerAuth
// @Produce json
// @Param page query int false "Page" default(1)
// @Param limit query int false "Limit" default(20) maximum(100)
// @Success 200 {object} response.Envelope{data=dto.AnnouncementList}
// @Router /api/v1/announcements [get]
func (h *AdminHandler) ListAnnouncements(c *gin.Context) {
	page, err := pageFromQuery(c, 20, 100)
	if err != nil {
		response.FromError(c, err)
		return
	}
	items, total, err := h.service.ListAnnouncements(c.Request.Context(), appmiddleware.MustActor(c), page)
	if err != nil {
		response.FromError(c, err)
		return
	}
	mapped := make([]dto.Announcement, 0, len(items))
	for _, item := range items {
		mapped = append(mapped, dto.AnnouncementFromModel(item))
	}
	response.Success(c, http.StatusOK, "get announcements successfully", dto.AnnouncementList{Items: mapped, Pagination: dto.Pagination{Page: page.Number, Limit: page.Limit, Total: total}})
}

// CreateAnnouncement godoc
// @Summary Publish an announcement (Owner only)
// @Description Author name and role come from the authenticated user. Images are absolute http(s) URLs.
// @Tags Announcements
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body dto.CreateAnnouncementRequest true "Announcement"
// @Success 201 {object} response.Envelope{data=dto.Announcement}
// @Failure 403 {object} response.Envelope
// @Router /api/v1/announcements [post]
func (h *AdminHandler) CreateAnnouncement(c *gin.Context) {
	var request dto.CreateAnnouncementRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.FromError(c, validationError("body", "title is required"))
		return
	}
	item, err := h.service.CreateAnnouncement(c.Request.Context(), appmiddleware.MustActor(c), service.AnnouncementCommand{Title: request.Title, Content: request.Content, ImageURLs: request.ImageURLs})
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "create announcement successfully", dto.AnnouncementFromModel(item))
}

// DeleteAnnouncement godoc
// @Summary Delete an announcement (Owner only)
// @Tags Announcements
// @Security BearerAuth
// @Produce json
// @Param id path string true "Announcement ID"
// @Success 200 {object} response.Envelope
// @Failure 404 {object} response.Envelope
// @Router /api/v1/announcements/{id} [delete]
func (h *AdminHandler) DeleteAnnouncement(c *gin.Context) {
	if err := h.service.DeleteAnnouncement(c.Request.Context(), appmiddleware.MustActor(c), c.Param("id")); err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "delete announcement successfully", nil)
}
