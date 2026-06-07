package ports

import (
	"context"
	"encoding/json"

	"github.com/konqi/oha-service-go/internal/domain/models"
)

// HAClient is the port interface for communicating with Home Assistant.
// Implementations live in the infrastructure layer.
type HAClient interface {
	// GetLabeledEntityIDs retrieves entity IDs that carry the given label.
	GetLabeledEntityIDs(ctx context.Context, label string) ([]string, error)

	// GetDeviceLabeledEntityIDs retrieves entity IDs belonging to devices with the given label.
	GetDeviceLabeledEntityIDs(ctx context.Context, label string) ([]string, error)

	// GetEntityStates retrieves the current state of every entity.
	GetEntityStates(ctx context.Context) ([]models.HomeAssistantEntity, error)

	// CallService invokes a Home Assistant service call.
	CallService(ctx context.Context, domain, service string, payload json.RawMessage) error
}
