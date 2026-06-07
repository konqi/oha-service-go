package mapper

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/konqi/oha-service-go/internal/domain/models"
)

// EntityIDToItemName converts a HA entity_id to an openHAB item name by replacing dots with underscores.
// Example: "switch.kitchen_light" → "switch_kitchen_light"
func EntityIDToItemName(entityID string) string {
	return strings.ReplaceAll(entityID, ".", "_")
}

// ItemNameToEntityID converts an openHAB item name back to a HA entity_id.
// Returns an empty string if the name does not start with a recognised HA domain prefix.
// Example: "switch_kitchen_light" → "switch.kitchen_light"
func ItemNameToEntityID(itemName string) string {
	recognizedPrefixes := []string{
		"switch_", "light_", "binary_sensor_", "sensor_",
		"input_boolean_", "cover_",
	}
	for _, prefix := range recognizedPrefixes {
		if strings.HasPrefix(itemName, prefix) {
			// Replace the underscore that acts as the domain separator (last char of prefix)
			// with a dot.  e.g. "switch_kitchen" → idx=6 → "switch" + "." + "kitchen"
			idx := len(prefix) - 1
			return itemName[:idx] + "." + itemName[idx+1:]
		}
	}
	return ""
}

// ToOHItem converts a HomeAssistantEntity to an OpenHABItem.
// Returns nil when the entity domain is not supported.
func ToOHItem(entity models.HomeAssistantEntity, baseURL string) *models.OpenHABItem {
	parts := strings.SplitN(entity.EntityID, ".", 2)
	if len(parts) < 2 {
		return nil
	}
	domain := parts[0]
	name := EntityIDToItemName(entity.EntityID)
	link := fmt.Sprintf("%s/rest/items/%s", baseURL, name)

	attrs := parseAttrs(entity.Attributes)

	label := getStringAttr(attrs, "friendly_name")
	if label == "" {
		label = name
	}

	itemType, state, gaValue := resolveTypeStateGA(entity, domain, attrs)
	if itemType == "" {
		return nil
	}

	metadata := buildMetadata(gaValue, extractRoomHint(attrs))

	return &models.OpenHABItem{
		Name:     name,
		Label:    label,
		Type:     itemType,
		State:    state,
		Link:     link,
		Editable: true,
		Metadata: metadata,
	}
}

// HACommand resolves an openHAB item command to a (domain, service, payload) tuple
// that can be forwarded to the Home Assistant service call API.
func HACommand(entityID, itemType, command string) (domain, service string, payload json.RawMessage, err error) {
	parts := strings.SplitN(entityID, ".", 2)
	if len(parts) < 2 {
		return "", "", nil, fmt.Errorf("invalid entity ID: %s", entityID)
	}
	haDomain := parts[0]

	switch itemType {
	case "Switch":
		return switchCommand(haDomain, entityID, command)
	case "Dimmer":
		return dimmerCommand(entityID, command)
	case "Color":
		return colorCommand(entityID, command)
	case "Rollershutter":
		return rollershutterCommand(entityID, command)
	default:
		return "", "", nil, fmt.Errorf("unsupported openHAB item type: %s", itemType)
	}
}

// --- domain resolution helpers ---

func resolveTypeStateGA(
	entity models.HomeAssistantEntity,
	domain string,
	attrs map[string]json.RawMessage,
) (itemType, state, gaValue string) {
	switch domain {
	case "switch", "input_boolean":
		st := "OFF"
		if entity.State == "on" {
			st = "ON"
		}
		return "Switch", st, "Switch"

	case "binary_sensor":
		st := "CLOSED"
		if entity.State == "on" {
			st = "OPEN"
		}
		return "Contact", st, "Sensor"

	case "sensor":
		gaVal := inferSensorGA(attrs)
		if _, parseErr := strconv.ParseFloat(entity.State, 64); parseErr == nil {
			return "Number", entity.State, gaVal
		}
		return "String", entity.State, gaVal

	case "light":
		return resolveLightItem(entity, attrs)

	case "cover":
		return resolveCoverItem(entity, attrs)

	default:
		return "", "", ""
	}
}

func resolveLightItem(
	entity models.HomeAssistantEntity,
	attrs map[string]json.RawMessage,
) (itemType, state, gaValue string) {
	isOn := entity.State == "on"
	_, hasColor := attrs["hs_color"]
	if !hasColor {
		_, hasColor = attrs["rgb_color"]
	}
	_, hasBrightness := attrs["brightness"]

	if hasColor {
		brightness := getFloatAttr(attrs, "brightness")
		if !isOn {
			brightness = 0
		}
		brightnessPct := int(math.Round(brightness / 255.0 * 100))
		h, s := getHSColor(attrs)

		var st string
		if isOn {
			st = fmt.Sprintf("%.1f,%.1f,%d", h, s, brightnessPct)
		} else {
			st = "0,0,0"
		}
		return "Color", st, "Light"
	}

	if hasBrightness {
		brightness := getFloatAttr(attrs, "brightness")
		if !isOn {
			brightness = 0
		}
		brightnessPct := int(math.Round(brightness / 255.0 * 100))
		return "Dimmer", strconv.Itoa(brightnessPct), "Light"
	}

	st := "OFF"
	if isOn {
		st = "ON"
	}
	return "Switch", st, "Light"
}

func resolveCoverItem(
	entity models.HomeAssistantEntity,
	attrs map[string]json.RawMessage,
) (itemType, state, gaValue string) {
	if pos, ok := getOptionalFloat(attrs, "current_position"); ok {
		// openHAB: 0 = open / 100 = closed; HA: 100 = open / 0 = closed
		ohPos := int(math.Round(100 - pos))
		return "Rollershutter", strconv.Itoa(ohPos), "Blinds"
	}
	st := "100" // assume closed
	if entity.State == "open" {
		st = "0"
	}
	return "Rollershutter", st, "Blinds"
}

// --- command helpers ---

func switchCommand(haDomain, entityID, command string) (string, string, json.RawMessage, error) {
	switch command {
	case "ON":
		return haDomain, "turn_on", mustMarshal(map[string]string{"entity_id": entityID}), nil
	case "OFF":
		return haDomain, "turn_off", mustMarshal(map[string]string{"entity_id": entityID}), nil
	default:
		return "", "", nil, fmt.Errorf("unsupported Switch command: %s", command)
	}
}

func dimmerCommand(entityID, command string) (string, string, json.RawMessage, error) {
	switch command {
	case "ON":
		return "homeassistant", "turn_on", mustMarshal(map[string]string{"entity_id": entityID}), nil
	case "OFF":
		return "homeassistant", "turn_off", mustMarshal(map[string]string{"entity_id": entityID}), nil
	}
	pct, err := strconv.ParseUint(command, 10, 8)
	if err != nil {
		return "", "", nil, fmt.Errorf("unsupported Dimmer command: %s", command)
	}
	if pct == 0 {
		return "homeassistant", "turn_off", mustMarshal(map[string]string{"entity_id": entityID}), nil
	}
	return "light", "turn_on", mustMarshal(map[string]interface{}{
		"entity_id":      entityID,
		"brightness_pct": pct,
	}), nil
}

func colorCommand(entityID, command string) (string, string, json.RawMessage, error) {
	switch command {
	case "ON":
		return "homeassistant", "turn_on", mustMarshal(map[string]string{"entity_id": entityID}), nil
	case "OFF":
		return "homeassistant", "turn_off", mustMarshal(map[string]string{"entity_id": entityID}), nil
	}

	// Numeric brightness percentage
	if pct, err := strconv.ParseUint(command, 10, 8); err == nil {
		if pct == 0 {
			return "homeassistant", "turn_off", mustMarshal(map[string]string{"entity_id": entityID}), nil
		}
		return "light", "turn_on", mustMarshal(map[string]interface{}{
			"entity_id":      entityID,
			"brightness_pct": pct,
		}), nil
	}

	// HSB triplet: "hue,saturation,brightness"
	parts := strings.Split(command, ",")
	if len(parts) == 3 {
		h, errH := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		s, errS := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		b, errB := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 8)
		if errH != nil || errS != nil || errB != nil {
			return "", "", nil, fmt.Errorf("invalid HSB values in command: %s", command)
		}
		if b == 0 {
			return "homeassistant", "turn_off", mustMarshal(map[string]string{"entity_id": entityID}), nil
		}
		return "light", "turn_on", mustMarshal(map[string]interface{}{
			"entity_id":      entityID,
			"hs_color":       []float64{h, s},
			"brightness_pct": b,
		}), nil
	}

	return "", "", nil, fmt.Errorf("unsupported Color command: %s", command)
}

func rollershutterCommand(entityID, command string) (string, string, json.RawMessage, error) {
	switch command {
	case "UP":
		return "cover", "open_cover", mustMarshal(map[string]string{"entity_id": entityID}), nil
	case "DOWN":
		return "cover", "close_cover", mustMarshal(map[string]string{"entity_id": entityID}), nil
	case "STOP":
		return "cover", "stop_cover", mustMarshal(map[string]string{"entity_id": entityID}), nil
	}
	// Positional command: openHAB 0=open/100=closed → HA 100=open/0=closed
	ohPos, err := strconv.ParseUint(command, 10, 8)
	if err != nil {
		return "", "", nil, fmt.Errorf("unsupported Rollershutter command: %s", command)
	}
	haPos := 100 - ohPos
	return "cover", "set_cover_position", mustMarshal(map[string]interface{}{
		"entity_id": entityID,
		"position":  haPos,
	}), nil
}

// --- attribute helpers ---

func parseAttrs(raw json.RawMessage) map[string]json.RawMessage {
	var attrs map[string]json.RawMessage
	_ = json.Unmarshal(raw, &attrs)
	return attrs
}

func getStringAttr(attrs map[string]json.RawMessage, key string) string {
	raw, ok := attrs[key]
	if !ok {
		return ""
	}
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func getFloatAttr(attrs map[string]json.RawMessage, key string) float64 {
	v, _ := getOptionalFloat(attrs, key)
	return v
}

func getOptionalFloat(attrs map[string]json.RawMessage, key string) (float64, bool) {
	raw, ok := attrs[key]
	if !ok {
		return 0, false
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		return 0, false
	}
	return f, true
}

func getHSColor(attrs map[string]json.RawMessage) (h, s float64) {
	raw, ok := attrs["hs_color"]
	if !ok {
		return 0, 0
	}
	var arr []float64
	if err := json.Unmarshal(raw, &arr); err != nil || len(arr) < 2 {
		return 0, 0
	}
	return arr[0], arr[1]
}

func inferSensorGA(attrs map[string]json.RawMessage) string {
	dc := strings.ToLower(getStringAttr(attrs, "device_class"))
	unit := strings.ToLower(getStringAttr(attrs, "unit_of_measurement"))

	if dc == "temperature" || strings.Contains(unit, "°c") || strings.Contains(unit, "°f") {
		return "TemperatureSensor"
	}
	if dc == "humidity" || unit == "%" {
		return "HumiditySensor"
	}
	return "Sensor"
}

func extractRoomHint(attrs map[string]json.RawMessage) string {
	for _, key := range []string{"room_hint", "suggested_area", "area", "room"} {
		if v := getStringAttr(attrs, key); v != "" {
			return v
		}
	}
	return ""
}

func buildMetadata(gaValue, roomHint string) json.RawMessage {
	ga := map[string]interface{}{"value": gaValue}
	if roomHint != "" {
		ga["config"] = map[string]string{"roomHint": roomHint}
	}
	metadata := map[string]interface{}{"ga": ga}
	b, _ := json.Marshal(metadata)
	return b
}

func mustMarshal(v interface{}) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("mustMarshal: %v", err))
	}
	return b
}
