package config

import (
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	ListenAddress string
	DatabasePath  string
	BackendToken  string
	FirecrawlKeys []string
	JinaKeys      []string
	TavilyKeys    []string
	ExaKeys       []string
	AIEndpoint    string
	AIAPIKey      string
	AIModel       string
	HTTPTimeout   time.Duration
}

func Load(getenv func(string) string) (Config, error) {
	config := Config{
		ListenAddress: firstValue(getenv("REMARKS_LISTEN_ADDR"), "127.0.0.1:17891"),
		DatabasePath:  firstValue(getenv("REMARKS_DB_PATH"), "data/remarks-classification.db"),
		BackendToken:  strings.TrimSpace(getenv("REMARKS_BACKEND_TOKEN")),
		FirecrawlKeys: splitKeys(getenv("FIRECRAWL_API_KEYS")),
		JinaKeys:      splitKeys(getenv("JINA_API_KEYS")),
		TavilyKeys:    splitKeys(getenv("TAVILY_API_KEYS")),
		ExaKeys:       splitKeys(getenv("EXA_API_KEYS")),
		AIEndpoint:    strings.TrimSpace(getenv("REMARKS_AI_ENDPOINT")),
		AIAPIKey:      strings.TrimSpace(getenv("REMARKS_AI_API_KEY")),
		AIModel:       strings.TrimSpace(getenv("REMARKS_AI_MODEL")),
		HTTPTimeout:   45 * time.Second,
	}
	if config.BackendToken == "" {
		return Config{}, errors.New("REMARKS_BACKEND_TOKEN is required")
	}
	if config.DatabasePath == "" {
		return Config{}, errors.New("REMARKS_DB_PATH cannot be empty")
	}
	host, _, err := net.SplitHostPort(config.ListenAddress)
	if err != nil {
		return Config{}, errors.New("REMARKS_LISTEN_ADDR must be a host:port pair")
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || !ip.IsLoopback() {
		return Config{}, errors.New("REMARKS_LISTEN_ADDR must use a loopback IP")
	}
	aiValues := 0
	for _, value := range []string{config.AIEndpoint, config.AIAPIKey, config.AIModel} {
		if value != "" {
			aiValues++
		}
	}
	if aiValues != 0 && aiValues != 3 {
		return Config{}, errors.New("REMARKS_AI_ENDPOINT, REMARKS_AI_API_KEY, and REMARKS_AI_MODEL must be configured together")
	}
	if aiValues == 3 {
		endpoint, err := url.Parse(config.AIEndpoint)
		if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Hostname() == "" || endpoint.User != nil {
			return Config{}, errors.New("REMARKS_AI_ENDPOINT must be an http(s) URL without embedded credentials")
		}
		if endpoint.Path == "" || endpoint.Path == "/" {
			endpoint.Path = "/v1/chat/completions"
			config.AIEndpoint = endpoint.String()
		}
	}
	return config, nil
}

func (c Config) AIConfigured() bool {
	return c.AIEndpoint != "" && c.AIAPIKey != "" && c.AIModel != ""
}

func splitKeys(value string) []string {
	seen := make(map[string]struct{})
	var keys []string
	for _, item := range strings.Split(value, ",") {
		key := strings.TrimSpace(item)
		if key == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	return keys
}

func firstValue(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}
