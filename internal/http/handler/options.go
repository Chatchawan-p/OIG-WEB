package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/oig-police/oig-web/internal/dto"
	appmiddleware "github.com/oig-police/oig-web/internal/http/middleware"
	"github.com/oig-police/oig-web/internal/http/response"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/service"
)

// ListOptions godoc
// @Summary List the choices offered in the member forms
// @Description Returns the rank, name prefix, department, and unit lists. A list that was never saved is at revision zero with the built-in defaults.
// @Tags Administration
// @Security BearerAuth
// @Produce json
// @Success 200 {object} response.Envelope{data=[]dto.OptionList}
// @Failure 401,403 {object} response.Envelope
// @Router /api/v1/options [get]
func (h *AdminHandler) ListOptions(c *gin.Context) {
	items, err := h.service.ListOptions(c.Request.Context(), appmiddleware.MustActor(c))
	if err != nil {
		response.FromError(c, err)
		return
	}
	views := make([]dto.OptionList, 0, len(items))
	for _, item := range items {
		views = append(views, optionListDTO(item))
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusOK, "get options successfully", views)
}

// UpdateOptionList godoc
// @Summary Change one option list
// @Description Owner only. Send the current revision and either the complete list (`items`) or only what changed: `remove` (names), `update` (`name`, optional `newName`, optional `image`; an empty image removes it), `add` (appended) and `order` (the complete final order, only when it changed). The two forms cannot be mixed. Each entry has a name and an optional small image data URL (PNG, WebP or JPEG, at most 32 KB). Names are trimmed and must be unique, and "-", "ไม่ระบุ" and "ไม่มี" are reserved. Existing members keep their stored values. A stale revision returns 409.
// @Tags Administration
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param kind path string true "List kind" Enums(rank,medicalPrefix,department,unit,generationRange)
// @Param body body dto.UpdateOptionListRequest true "Current revision plus either the complete list or the changes"
// @Success 200 {object} response.Envelope{data=dto.OptionList}
// @Failure 400,401,403,404,409 {object} response.Envelope
// @Router /api/v1/options/{kind} [patch]
func (h *AdminHandler) UpdateOptionList(c *gin.Context) {
	var body dto.UpdateOptionListRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 6<<20)
	if c.ShouldBindJSON(&body) != nil {
		response.FromError(c, validationError("body", "revision and either items or changes are required"))
		return
	}
	partial := len(body.Add) > 0 || len(body.Update) > 0 || len(body.Remove) > 0 || len(body.Order) > 0
	switch {
	case body.Items != nil && partial:
		response.FromError(c, validationError("items", "cannot be combined with add, update, remove or order"))
		return
	case body.Items == nil && !partial:
		response.FromError(c, validationError("body", "send items, or at least one of add, update, remove or order"))
		return
	}
	actor := appmiddleware.MustActor(c)
	var (
		item service.OptionListView
		err  error
	)
	if partial {
		change := service.OptionListChange{Remove: body.Remove, Order: body.Order}
		for _, entry := range body.Update {
			change.Update = append(change.Update, service.OptionItemChange{Name: entry.Name, NewName: entry.NewName, Image: entry.Image, Ends: entry.Ends})
		}
		for _, entry := range body.Add {
			change.Add = append(change.Add, model.OptionItem{Name: entry.Name, Image: entry.Image, Ends: entry.Ends})
		}
		item, err = h.service.PatchOptionList(c.Request.Context(), actor, c.Param("kind"), change, *body.Revision)
	} else {
		items := make([]model.OptionItem, 0, len(body.Items))
		for _, entry := range body.Items {
			items = append(items, model.OptionItem{Name: entry.Name, Image: entry.Image, Ends: entry.Ends})
		}
		item, err = h.service.UpdateOptionList(c.Request.Context(), actor, c.Param("kind"), items, *body.Revision)
	}
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "options saved", optionListDTO(item))
}

func optionListDTO(item service.OptionListView) dto.OptionList {
	items := make([]dto.OptionItem, 0, len(item.Items))
	for _, entry := range item.Items {
		items = append(items, dto.OptionItem{Name: entry.Name, Image: entry.Image, Ends: entry.Ends})
	}
	return dto.OptionList{Kind: item.Kind, Label: item.Label, Revision: item.Revision, Items: items, Defaults: item.Defaults}
}
