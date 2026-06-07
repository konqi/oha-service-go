package haclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/konqi/oha-service-go/internal/domain/models"
)

// RestAPIHAClient implements ports.HAClient via the Home Assistant REST API.
type RestAPIHAClient struct {
	baseURL string
	token   string
	http    *http.Client
}

// New creates a new RestAPIHAClient.
func New(baseURL, token string) *RestAPIHAClient {
	return &RestAPIHAClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

// GetLabeledEntityIDs fetches entity IDs that carry the given label via the HA template API.
func (c *RestAPIHAClient) GetLabeledEntityIDs(ctx context.Context, label string) ([]string, error) {
	template := fmt.Sprintf("{{ label_entities('%s') | to_json }}", label)
	result, err := c.renderTemplate(ctx, template)
	if err != nil {
		return nil, fmt.Errorf("get labeled entities for %q: %w", label, err)
	}
	var ids []string
	if err := json.Unmarshal([]byte(result), &ids); err != nil {
		return nil, fmt.Errorf("parse labeled entity IDs for %q: %w", label, err)
	}
	slog.Info("Fetched entities by entity label", "label", label, "count", len(ids))
	return ids, nil
}

// GetDeviceLabeledEntityIDs fetches entity IDs for devices that carry the given label.
func (c *RestAPIHAClient) GetDeviceLabeledEntityIDs(ctx context.Context, label string) ([]string, error) {
	escaped := strings.ReplaceAll(label, "'", "\\'")
	template := fmt.Sprintf(
		"{%% set ns = namespace(ids=[]) %%}{%% for d in label_devices('%s') %%}{%% set ns.ids = ns.ids + device_entities(d) %%}{%% endfor %%}{{ ns.ids | unique | list | to_json }}",
		escaped,
	)
	result, err := c.renderTemplate(ctx, template)
	if err != nil {
		return nil, fmt.Errorf("get device-labeled entities for %q: %w", label, err)
	}
	var ids []string
	if err := json.Unmarshal([]byte(result), &ids); err != nil {
		return nil, fmt.Errorf("parse device-labeled entity IDs for %q: %w", label, err)
	}
	slog.Info("Fetched entities by device label", "label", label, "count", len(ids))
	return ids, nil
}

// GetEntityStates fetches the current state of every entity from Home Assistant.
func (c *RestAPIHAClient) GetEntityStates(ctx context.Context) ([]models.HomeAssistantEntity, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/states", nil)
	if err != nil {
		return nil, err
	}
	c.setAuth(req)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch entity states: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HA states API %d: %s", resp.StatusCode, body)
	}

	var entities []models.HomeAssistantEntity
	if err := json.NewDecoder(resp.Body).Decode(&entities); err != nil {
		return nil, fmt.Errorf("decode entity states: %w", err)
	}
	slog.Debug("Fetched entity states from Home Assistant", "count", len(entities))
	return entities, nil
}

// CallService invokes a Home Assistant service call.
func (c *RestAPIHAClient) CallService(ctx context.Context, domain, service string, payload json.RawMessage) error {
	url := fmt.Sprintf("%s/api/services/%s/%s", c.baseURL, domain, service)
	slog.Info("Calling HA service", "domain", domain, "service", service)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("call service %s/%s: %w", domain, service, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HA service %s/%s returned %d: %s", domain, service, resp.StatusCode, body)
	}
	slog.Info("HA service call successful", "domain", domain, "service", service)
	return nil
}

func (c *RestAPIHAClient) renderTemplate(ctx context.Context, template string) (string, error) {
	encoded, err := json.Marshal(map[string]string{"template": template})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/template", bytes.NewReader(encoded))
	if err != nil {
		return "", err
	}
	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("HA template API request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("HA template API %d: %s", resp.StatusCode, body)
	}
	result, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read template response: %w", err)
	}
	slog.Debug("HA template rendered", "result", string(result))
	return string(result), nil
}

func (c *RestAPIHAClient) setAuth(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+c.token)
}
