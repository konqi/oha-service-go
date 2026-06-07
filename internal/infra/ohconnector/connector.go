// Package ohconnector implements the openHAB Cloud adapter.
//
// It connects to the openHAB Cloud via Socket.IO, listens for proxied HTTP
// requests emitted as "request" events, routes them through the domain layer,
// and replies with "responseHeader" / "responseContentBinary" / "responseFinished"
// events — exactly the wire protocol expected by openhab-cloud.
package ohconnector

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/konqi/oha-service-go/internal/config"
	"github.com/konqi/oha-service-go/internal/domain/mapper"
	"github.com/konqi/oha-service-go/internal/domain/models"
	"github.com/konqi/oha-service-go/internal/domain/ports"
	"github.com/konqi/oha-service-go/internal/infra/ohconnector/socketio"
)

const (
	openHABVersion = "4.2.0"
	clientVersion  = "oha-service-go/1.0.0"
	remoteAccess   = "true"

	reconnectMinDelay = 2 * time.Second
	reconnectMaxDelay = 60 * time.Second

	// Timeout applied to individual Home Assistant API calls.
	haCallTimeout = 10 * time.Second

	// Maximum time allowed to process a single proxied request end-to-end.
	requestTimeout = 15 * time.Second

	// Small delay between responseContentBinary and responseFinished to avoid
	// server-side race conditions in openhab-cloud.
	emitDelay = 10 * time.Millisecond

	// Base URL used in the openHAB item "link" field.  The cloud does not
	// follow this URL; it is required by the schema but the value is cosmetic.
	itemBaseURL = "http://localhost:8080"
)

// Connector bridges Home Assistant entities to the openHAB Cloud via Socket.IO.
type Connector struct {
	cfg      *config.Config
	haClient ports.HAClient
}

// New creates a Connector.
func New(cfg *config.Config, haClient ports.HAClient) *Connector {
	return &Connector{cfg: cfg, haClient: haClient}
}

// Run connects to openHAB Cloud and handles requests until ctx is cancelled.
// It automatically retries failed or dropped connections with exponential backoff.
func (c *Connector) Run(ctx context.Context) error {
	slog.Info("Connecting to openHAB Cloud", "url", c.cfg.OHCloudURL)

	attempt := 0
	for {
		if ctx.Err() != nil {
			slog.Info("Shutdown signal received, stopping")
			return nil
		}

		client := socketio.NewClient()

		// Register event handlers before dialling so there is no race between
		// handler registration and the read loop started by Dial.
		client.On("request", func(data json.RawMessage) {
			go c.handleRequest(ctx, client, data)
		})
		client.On("message", func(data json.RawMessage) {
			slog.Debug("Socket.IO 'message' event received", "data", string(data))
		})

		if err := client.Dial(c.cfg.OHCloudURL, socketio.DialOptions{
			ExtraHeaders: map[string]string{
				"uuid":           c.cfg.OHUuid,
				"secret":         c.cfg.OHSecret,
				"openhabversion": openHABVersion,
				"clientversion":  clientVersion,
				"remoteaccess":   remoteAccess,
			},
		}); err != nil {
			attempt++
			delay := backoffDelay(attempt)
			slog.Warn("openHAB Cloud connect failed, retrying",
				"attempt", attempt,
				"retry_in", delay,
				"err", err,
			)
			if err := waitForReconnect(ctx, delay); err != nil {
				return nil
			}
			continue
		}

		attempt = 0
		slog.Info("Service running — press Ctrl+C to stop")

		select {
		case <-ctx.Done():
			slog.Info("Shutdown signal received, stopping")
			return nil
		case <-client.Closed():
			attempt++
			delay := backoffDelay(attempt)
			slog.Warn("Socket.IO connection closed, reconnecting",
				"attempt", attempt,
				"retry_in", delay,
			)
			if err := waitForReconnect(ctx, delay); err != nil {
				return nil
			}
		}
	}
}

func backoffDelay(attempt int) time.Duration {
	if attempt < 1 {
		return reconnectMinDelay
	}
	delay := reconnectMinDelay << (attempt - 1)
	if delay > reconnectMaxDelay {
		return reconnectMaxDelay
	}
	return delay
}

func waitForReconnect(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// --- Request handling ---

// proxyRequest holds the fields we care about from an openhab-cloud "request" event.
type proxyRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   string          `json:"body"`
}

func (c *Connector) handleRequest(ctx context.Context, client *socketio.Client, raw json.RawMessage) {
	var req proxyRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		slog.Warn("Failed to parse proxy request payload", "err", err, "raw", string(raw))
		return
	}
	if len(req.ID) == 0 {
		req.ID = json.RawMessage("null")
	}
	idStr := displayID(req.ID)
	slog.Debug("Received proxy request", "id", idStr, "method", req.Method, "path", req.Path)

	reqCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	status, body, contentType := c.route(reqCtx, req.Method, req.Path, req.Body)

	if err := c.emitResponse(client, req.ID, idStr, status, body, contentType); err != nil {
		slog.Error("Failed to emit response", "id", idStr, "err", err)
	}
}

// route maps (method, path) to a handler and returns (statusCode, body, contentType).
func (c *Connector) route(ctx context.Context, method, path, body string) (int, string, string) {
	// Strip query string
	cleanPath := path
	if idx := strings.Index(path, "?"); idx != -1 {
		cleanPath = path[:idx]
	}
	cleanPath = strings.TrimRight(cleanPath, "/")

	switch {
	case cleanPath == "/rest/items":
		if method == "GET" {
			return c.serveGetAllItems(ctx)
		}
		return 405, "Method Not Allowed", "text/plain"

	case strings.HasPrefix(cleanPath, "/rest/items/"):
		itemName := strings.TrimPrefix(cleanPath, "/rest/items/")
		if method == "GET" {
			return c.serveGetItem(ctx, itemName)
		}
		if method == "POST" {
			return c.serveItemCommand(ctx, itemName, body)
		}
		return 405, "Method Not Allowed", "text/plain"

	case cleanPath == "/rest/sitemaps":
		return c.serveGetSitemaps(ctx)

	case cleanPath == "/rest":
		return c.serveRestRoot()

	default:
		slog.Debug("Unknown path, returning 404", "path", cleanPath)
		return 404, "Not Found", "text/plain"
	}
}

func (c *Connector) serveGetAllItems(ctx context.Context) (int, string, string) {
	items, err := c.fetchExposedItems(ctx)
	if err != nil {
		slog.Warn("Could not fetch exposed items, returning empty list", "err", err)
		return 200, "[]", "application/json"
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	sort.Strings(names)
	slog.Debug("Serving openHAB items", "items", names)

	b, err := json.Marshal(items)
	if err != nil {
		return 500, "Internal Server Error", "text/plain"
	}
	return 200, string(b), "application/json"
}

func (c *Connector) serveGetItem(ctx context.Context, itemName string) (int, string, string) {
	entityID := mapper.ItemNameToEntityID(itemName)
	if entityID == "" {
		return 404, "Not Found", "text/plain"
	}

	exposed, err := c.fetchExposedIDs(ctx)
	if err != nil || !exposed[entityID] {
		return 404, "Not Found", "text/plain"
	}

	states, err := c.fetchStates(ctx)
	if err != nil {
		return 404, "Not Found", "text/plain"
	}

	for _, entity := range states {
		if entity.EntityID == entityID && c.passesFilter(entity) {
			item := mapper.ToOHItem(entity, itemBaseURL)
			if item == nil {
				return 404, "Not Found", "text/plain"
			}
			b, _ := json.Marshal(item)
			return 200, string(b), "application/json"
		}
	}
	return 404, "Not Found", "text/plain"
}

func (c *Connector) serveItemCommand(ctx context.Context, itemName, command string) (int, string, string) {
	entityID := mapper.ItemNameToEntityID(itemName)
	if entityID == "" {
		return 404, "Not Found", "text/plain"
	}

	exposed, err := c.fetchExposedIDs(ctx)
	if err != nil || !exposed[entityID] {
		if err != nil {
			slog.Warn("Could not fetch exposed entity IDs", "err", err)
			return 503, "Service Unavailable", "text/plain"
		}
		return 404, "Not Found", "text/plain"
	}

	states, err := c.fetchStates(ctx)
	if err != nil {
		return 503, "Service Unavailable", "text/plain"
	}

	var entity *models.HomeAssistantEntity
	for i := range states {
		if states[i].EntityID == entityID {
			entity = &states[i]
			break
		}
	}
	if entity == nil || !c.passesFilter(*entity) {
		return 404, "Not Found", "text/plain"
	}

	item := mapper.ToOHItem(*entity, itemBaseURL)
	if item == nil {
		return 404, "Not Found", "text/plain"
	}

	haDomain, haService, payload, err := mapper.HACommand(entityID, item.Type, command)
	if err != nil {
		slog.Warn("Invalid command for item", "item", itemName, "command", command, "err", err)
		return 400, "Bad Request", "text/plain"
	}

	callCtx, cancel := context.WithTimeout(ctx, haCallTimeout)
	defer cancel()
	if err := c.haClient.CallService(callCtx, haDomain, haService, payload); err != nil {
		slog.Warn("HA service call failed", "err", err)
		return 503, "Service Unavailable", "text/plain"
	}
	return 200, "Command accepted", "text/plain"
}

func (c *Connector) serveGetSitemaps(ctx context.Context) (int, string, string) {
	items, _ := c.fetchExposedItems(ctx)

	type widget struct {
		Item  map[string]string `json:"item"`
		Label string            `json:"label"`
		Type  string            `json:"type"`
	}
	widgets := make([]widget, len(items))
	for i, it := range items {
		widgets[i] = widget{
			Item:  map[string]string{"name": it.Name},
			Label: it.Label,
			Type:  "Default",
		}
	}
	b, _ := json.Marshal(map[string]interface{}{
		"name":    "My Smart Home",
		"label":   "My Smart Home",
		"widgets": widgets,
	})
	return 200, string(b), "application/json"
}

func (c *Connector) serveRestRoot() (int, string, string) {
	b, _ := json.Marshal(map[string]interface{}{
		"version": openHABVersion,
		"links": map[string]string{
			"items":    "/rest/items",
			"sitemaps": "/rest/sitemaps",
		},
	})
	return 200, string(b), "application/json"
}

// --- Response emission ---

func (c *Connector) emitResponse(
	client *socketio.Client,
	requestID json.RawMessage,
	idDisplay string,
	status int,
	body, contentType string,
) error {
	statusText := "OK"
	if status >= 400 {
		statusText = "Error"
	}

	if err := client.Emit("responseHeader", map[string]interface{}{
		"id":                 requestID,
		"responseStatusCode": status,
		"responseStatusText": statusText,
		"headers":            map[string]string{"Content-Type": contentType},
	}); err != nil {
		return fmt.Errorf("emit responseHeader: %w", err)
	}

	if err := client.Emit("responseContentBinary", map[string]interface{}{
		"id":   requestID,
		"body": body,
	}); err != nil {
		return fmt.Errorf("emit responseContentBinary: %w", err)
	}

	// Short pause before responseFinished to prevent server-side race conditions.
	time.Sleep(emitDelay)

	if err := client.Emit("responseFinished", map[string]interface{}{
		"id": requestID,
	}); err != nil {
		return fmt.Errorf("emit responseFinished: %w", err)
	}

	slog.Info("Request handled", "id", idDisplay, "status", status)
	return nil
}

// --- Data access helpers ---

func (c *Connector) fetchExposedIDs(ctx context.Context) (map[string]bool, error) {
	result := make(map[string]bool)

	if label := c.cfg.HAEntityLabel; label != "" {
		ids, err := withTimeout(ctx, haCallTimeout, func(tCtx context.Context) ([]string, error) {
			return c.haClient.GetLabeledEntityIDs(tCtx, label)
		})
		if err != nil {
			return nil, fmt.Errorf("get entity-label IDs: %w", err)
		}
		for _, id := range ids {
			result[id] = true
		}
	}

	if label := c.cfg.HADeviceLabel; label != "" {
		ids, err := withTimeout(ctx, haCallTimeout, func(tCtx context.Context) ([]string, error) {
			return c.haClient.GetDeviceLabeledEntityIDs(tCtx, label)
		})
		if err != nil {
			return nil, fmt.Errorf("get device-label IDs: %w", err)
		}
		for _, id := range ids {
			result[id] = true
		}
	}

	slog.Debug("Resolved exposed entity IDs", "count", len(result))
	return result, nil
}

func (c *Connector) fetchExposedItems(ctx context.Context) ([]models.OpenHABItem, error) {
	exposedIDs, err := c.fetchExposedIDs(ctx)
	if err != nil {
		return nil, err
	}
	if len(exposedIDs) == 0 {
		return nil, nil
	}

	states, err := c.fetchStates(ctx)
	if err != nil {
		return nil, err
	}

	var items []models.OpenHABItem
	for _, entity := range states {
		if !exposedIDs[entity.EntityID] {
			continue
		}
		if !c.passesFilter(entity) {
			continue
		}
		if item := mapper.ToOHItem(entity, itemBaseURL); item != nil {
			items = append(items, *item)
		}
	}
	return items, nil
}

func (c *Connector) fetchStates(ctx context.Context) ([]models.HomeAssistantEntity, error) {
	return withTimeout(ctx, haCallTimeout, c.haClient.GetEntityStates)
}

func (c *Connector) passesFilter(entity models.HomeAssistantEntity) bool {
	domain := domainOf(entity.EntityID)
	if domain == "" {
		return false
	}
	var attrs map[string]json.RawMessage
	_ = json.Unmarshal(entity.Attributes, &attrs)
	var dc string
	if raw, ok := attrs["device_class"]; ok {
		_ = json.Unmarshal(raw, &dc)
	}
	return c.cfg.ExposeFilter.Allows(domain, dc)
}

// --- Utility helpers ---

// withTimeout runs fn with a derived context that has a deadline of timeout.
func withTimeout[T any](
	ctx context.Context,
	timeout time.Duration,
	fn func(context.Context) (T, error),
) (T, error) {
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return fn(tCtx)
}

func domainOf(entityID string) string {
	if idx := strings.Index(entityID, "."); idx != -1 {
		return entityID[:idx]
	}
	return ""
}

func displayID(id json.RawMessage) string {
	if len(id) == 0 {
		return "unknown"
	}
	var n json.Number
	if err := json.Unmarshal(id, &n); err == nil {
		return n.String()
	}
	var s string
	if err := json.Unmarshal(id, &s); err == nil {
		return s
	}
	return string(id)
}
