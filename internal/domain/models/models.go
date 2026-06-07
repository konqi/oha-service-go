package models

import "encoding/json"

// HomeAssistantEntity represents a state record returned by the Home Assistant REST API.
type HomeAssistantEntity struct {
	EntityID   string          `json:"entity_id"`
	State      string          `json:"state"`
	Attributes json.RawMessage `json:"attributes"`
}

// OpenHABItem represents an openHAB item as expected by the openHAB Cloud REST API.
type OpenHABItem struct {
	Name     string          `json:"name"`
	Label    string          `json:"label"`
	Type     string          `json:"type"`
	State    string          `json:"state"`
	Link     string          `json:"link"`
	Editable bool            `json:"editable"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
}
