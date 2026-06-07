package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// ExposeFilter controls which Home Assistant entity domains and device classes are exposed.
type ExposeFilter struct {
	all   bool
	rules map[string]*[]string // domain → nil means all classes; non-nil means only listed classes
}

// ParseExposeFilter parses the HA_EXPOSE_FILTER environment variable value.
// "*" or empty string exposes everything. Otherwise a comma-separated list of
// domain tokens, optionally with device-class restrictions in parentheses.
// Example: "light,switch,sensor(temperature,humidity),cover"
func ParseExposeFilter(raw string) (ExposeFilter, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "*" {
		return ExposeFilter{all: true}, nil
	}

	tokens, err := splitTopLevel(trimmed)
	if err != nil {
		return ExposeFilter{}, err
	}

	rules := make(map[string]*[]string)
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}

		if idx := strings.Index(token, "("); idx != -1 {
			if !strings.HasSuffix(token, ")") {
				return ExposeFilter{}, fmt.Errorf("invalid filter token %q: missing closing ')'", token)
			}
			domain := normalizeDomain(token[:idx])
			classesRaw := token[idx+1 : len(token)-1]
			var classes []string
			for _, cls := range strings.Split(classesRaw, ",") {
				cls = strings.ToLower(strings.TrimSpace(cls))
				if cls != "" {
					classes = append(classes, cls)
				}
			}
			if len(classes) == 0 {
				rules[domain] = nil
			} else {
				rules[domain] = &classes
			}
		} else {
			rules[normalizeDomain(token)] = nil
		}
	}

	if len(rules) == 0 {
		return ExposeFilter{all: true}, nil
	}
	return ExposeFilter{rules: rules}, nil
}

// Allows reports whether an entity with the given domain and device class passes the filter.
func (f ExposeFilter) Allows(domain, deviceClass string) bool {
	if f.all {
		return true
	}
	classes, ok := f.rules[normalizeDomain(domain)]
	if !ok {
		return false
	}
	if classes == nil {
		return true // all device classes are allowed for this domain
	}
	dc := strings.ToLower(strings.TrimSpace(deviceClass))
	for _, c := range *classes {
		if c == dc {
			return true
		}
	}
	return false
}

func splitTopLevel(raw string) ([]string, error) {
	var parts []string
	var current strings.Builder
	depth := 0

	for _, ch := range raw {
		switch ch {
		case '(':
			depth++
			current.WriteRune(ch)
		case ')':
			if depth == 0 {
				return nil, fmt.Errorf("invalid filter: unbalanced ')'")
			}
			depth--
			current.WriteRune(ch)
		case ',':
			if depth == 0 {
				if s := strings.TrimSpace(current.String()); s != "" {
					parts = append(parts, s)
				}
				current.Reset()
			} else {
				current.WriteRune(ch)
			}
		default:
			current.WriteRune(ch)
		}
	}

	if depth != 0 {
		return nil, fmt.Errorf("invalid filter: missing closing ')'")
	}
	if s := strings.TrimSpace(current.String()); s != "" {
		parts = append(parts, s)
	}
	return parts, nil
}

func normalizeDomain(raw string) string {
	d := strings.ToLower(strings.TrimSpace(raw))
	if d == "shutter" {
		return "cover"
	}
	return d
}

// Config holds all service configuration parameters.
type Config struct {
	HAUrl         string
	HAToken       string
	OHCloudURL    string
	OHUuid        string
	OHSecret      string
	HAEntityLabel string
	HADeviceLabel string // empty string means not configured
	ExposeFilter  ExposeFilter
	LogLevel      string
}

// Load reads configuration from environment variables, loading a .env file first if present.
func Load() (*Config, error) {
	_ = godotenv.Load() // ignore missing .env file

	required := func(key string) (string, error) {
		v := os.Getenv(key)
		if v == "" {
			return "", fmt.Errorf("%s must be set", key)
		}
		return v, nil
	}

	haURL, err := required("HOME_ASSISTANT_URL")
	if err != nil {
		return nil, err
	}
	haToken, err := required("HOME_ASSISTANT_TOKEN")
	if err != nil {
		return nil, err
	}
	ohCloudURL, err := required("OPENHAB_CLOUD_URL")
	if err != nil {
		return nil, err
	}
	ohUUID, err := required("OPENHAB_UUID")
	if err != nil {
		return nil, err
	}
	ohSecret, err := required("OPENHAB_SECRET")
	if err != nil {
		return nil, err
	}

	haEntityLabel := os.Getenv("HA_ENTITY_LABEL")
	if haEntityLabel == "" {
		haEntityLabel = os.Getenv("HA_LABEL") // backward-compat alias
	}
	if haEntityLabel == "" {
		haEntityLabel = "cloud"
	}

	haDeviceLabel := os.Getenv("HA_DEVICE_LABEL")

	filterRaw := os.Getenv("HA_EXPOSE_FILTER")
	if filterRaw == "" {
		filterRaw = "*"
	}
	exposeFilter, err := ParseExposeFilter(filterRaw)
	if err != nil {
		return nil, fmt.Errorf("invalid HA_EXPOSE_FILTER: %w", err)
	}

	logLevel := os.Getenv("LOG_LEVEL")
	if logLevel == "" {
		logLevel = "info"
	}

	return &Config{
		HAUrl:         strings.TrimRight(haURL, "/"),
		HAToken:       haToken,
		OHCloudURL:    strings.TrimRight(ohCloudURL, "/"),
		OHUuid:        ohUUID,
		OHSecret:      ohSecret,
		HAEntityLabel: haEntityLabel,
		HADeviceLabel: haDeviceLabel,
		ExposeFilter:  exposeFilter,
		LogLevel:      logLevel,
	}, nil
}
