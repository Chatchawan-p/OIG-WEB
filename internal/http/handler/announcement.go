package handler

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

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
// @Description Author name and role come from the authenticated user. Send JSON with imageUrls (absolute http(s) links), or multipart/form-data with title, content, imageUrls (repeated) and images (files, JPEG/PNG/WebP). Links and files together are limited to 10.
// @Tags Announcements
// @Security BearerAuth
// @Accept json,mpfd
// @Produce json
// @Param request body dto.CreateAnnouncementRequest true "Announcement"
// @Success 201 {object} response.Envelope{data=dto.Announcement}
// @Failure 403 {object} response.Envelope
// @Router /api/v1/announcements [post]
func (h *AdminHandler) CreateAnnouncement(c *gin.Context) {
	command := service.AnnouncementCommand{}
	if strings.HasPrefix(c.ContentType(), "multipart/") {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.maxBodyBytes)
		if err := c.Request.ParseMultipartForm(h.maxBodyBytes); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				response.Failure(c, http.StatusRequestEntityTooLarge, "image upload is too large", "PAYLOAD_TOO_LARGE", nil)
				return
			}
			response.FromError(c, validationError("images", "multipart request is invalid or too large"))
			return
		}
		command.Title, command.Content = c.PostForm("title"), c.PostForm("content")
		command.ImageURLs = c.PostFormArray("imageUrls")
		headers := c.Request.MultipartForm.File["images"]
		if len(headers) > service.MaxAnnouncementImages {
			response.FromError(c, validationError("images", fmt.Sprintf("at most %d images are allowed", service.MaxAnnouncementImages)))
			return
		}
		for _, header := range headers {
			file, err := header.Open()
			if err != nil {
				response.FromError(c, validationError("images", "cannot read image"))
				return
			}
			defer file.Close()
			command.Images = append(command.Images, service.EvidenceUpload{Name: header.Filename, Reader: file})
		}
	} else {
		var request dto.CreateAnnouncementRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			response.FromError(c, validationError("body", "title is required"))
			return
		}
		command.Title, command.Content, command.ImageURLs = request.Title, request.Content, request.ImageURLs
	}
	item, err := h.service.CreateAnnouncement(c.Request.Context(), appmiddleware.MustActor(c), command)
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

// AnnouncementImage godoc
// @Summary Retrieve an uploaded announcement image
// @Tags Announcements
// @Security BearerAuth
// @Produce image/jpeg,image/png,image/webp
// @Param id path string true "Image ID"
// @Success 200 {file} binary
// @Failure 404 {object} response.Envelope
// @Router /api/v1/announcement-images/{id} [get]
func (h *AdminHandler) AnnouncementImage(c *gin.Context) {
	reader, contentType, filename, err := h.service.AnnouncementImage(c.Request.Context(), appmiddleware.MustActor(c), c.Param("id"))
	if err != nil {
		response.FromError(c, err)
		return
	}
	defer reader.Close()
	c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": filename}))
	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "private, no-store")
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, reader)
}
