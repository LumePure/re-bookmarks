package config

import (
	"reflect"
	"testing"
)

func TestLoadUsesLoopbackDefaultsAndSplitsProviderKeys(t *testing.T) {
	environment := map[string]string{
		"REMARKS_BACKEND_TOKEN": "local-token",
		"FIRECRAWL_API_KEYS":    " fire-one,fire-two ",
		"JINA_API_KEYS":         "jina-one",
		"TAVILY_API_KEYS":       "tavily-one,,tavily-two",
		"EXA_API_KEYS":          "exa-one",
		"REMARKS_AI_ENDPOINT":   "https://ai.example.com/v1/chat/completions",
		"REMARKS_AI_API_KEY":    "classification-key",
		"REMARKS_AI_MODEL":      "classification-model",
	}

	config, err := Load(func(name string) string { return environment[name] })
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if config.ListenAddress != "127.0.0.1:17891" {
		t.Fatalf("listen address = %q", config.ListenAddress)
	}
	if config.DatabasePath != "data/remarks-classification.db" {
		t.Fatalf("database path = %q", config.DatabasePath)
	}
	if !reflect.DeepEqual(config.FirecrawlKeys, []string{"fire-one", "fire-two"}) {
		t.Fatalf("firecrawl keys = %#v", config.FirecrawlKeys)
	}
	if !reflect.DeepEqual(config.TavilyKeys, []string{"tavily-one", "tavily-two"}) {
		t.Fatalf("tavily keys = %#v", config.TavilyKeys)
	}
	if config.AIEndpoint != "https://ai.example.com/v1/chat/completions" || config.AIModel != "classification-model" {
		t.Fatalf("AI config = %#v", config)
	}
}

func TestLoadRequiresCompleteAIConfiguration(t *testing.T) {
	environment := map[string]string{
		"REMARKS_BACKEND_TOKEN": "local-token",
		"REMARKS_AI_ENDPOINT":   "https://ai.example.com/v1/chat/completions",
	}
	if _, err := Load(func(name string) string { return environment[name] }); err == nil {
		t.Fatal("Load() error = nil, want incomplete AI configuration error")
	}
}

func TestLoadExpandsAIBaseURLToChatCompletions(t *testing.T) {
	environment := map[string]string{
		"REMARKS_BACKEND_TOKEN": "local-token",
		"REMARKS_AI_ENDPOINT":   "https://api.a6api.com",
		"REMARKS_AI_API_KEY":    "classification-key",
		"REMARKS_AI_MODEL":      "classification-model",
	}
	config, err := Load(func(name string) string { return environment[name] })
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if config.AIEndpoint != "https://api.a6api.com/v1/chat/completions" {
		t.Fatalf("AI endpoint = %q", config.AIEndpoint)
	}
}

func TestLoadRequiresBackendToken(t *testing.T) {
	if _, err := Load(func(string) string { return "" }); err == nil {
		t.Fatal("Load() error = nil, want missing token error")
	}
}

func TestLoadRejectsNonLoopbackListenAddress(t *testing.T) {
	environment := map[string]string{
		"REMARKS_BACKEND_TOKEN": "local-token",
		"REMARKS_LISTEN_ADDR":   "0.0.0.0:17891",
	}
	if _, err := Load(func(name string) string { return environment[name] }); err == nil {
		t.Fatal("Load() error = nil, want non-loopback rejection")
	}
}
