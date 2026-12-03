package dto

type OptionItem struct {
	Name  string `json:"name" example:"K-9"`
	Image string `json:"image,omitempty" example:"data:image/webp;base64,UklGR..."`
	// Ends applies to the employmentStatus list only: true when the status means the person left service.
	Ends bool `json:"ends,omitempty" example:"false"`
}

type OptionList struct {
	Kind     string       `json:"kind" enums:"rank,medicalPrefix,department,unit,generationRange,employmentStatus,disciplineLevel" example:"unit"`
	Label    string       `json:"label" example:"หน่วย"`
	Revision int64        `json:"revision" example:"0"`
	Items    []OptionItem `json:"items"`
	Defaults []string     `json:"defaults"`
}

// OptionItemUpdate edits one existing entry. Omit newName to keep the name and image to keep the stored image;
// an empty image removes it.
type OptionItemUpdate struct {
	Name    string  `json:"name" binding:"required" example:"DOA"`
	NewName *string `json:"newName,omitempty" example:"DOA-2"`
	Image   *string `json:"image,omitempty" example:"data:image/webp;base64,UklGR..."`
	Ends    *bool   `json:"ends,omitempty" example:"true"`
}

// UpdateOptionListRequest either replaces the list (items) or changes part of it (add, update, remove, order).
// The two forms cannot be mixed.
type UpdateOptionListRequest struct {
	Revision *int64             `json:"revision" binding:"required" example:"0"`
	Items    []OptionItem       `json:"items,omitempty"`
	Add      []OptionItem       `json:"add,omitempty"`
	Update   []OptionItemUpdate `json:"update,omitempty"`
	Remove   []string           `json:"remove,omitempty" example:"Old unit"`
	Order    []string           `json:"order,omitempty"`
}
