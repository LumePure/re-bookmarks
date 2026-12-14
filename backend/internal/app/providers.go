package app

import (
	"net/http"

	"github.com/waangzh/re-bookmarks/backend/internal/config"
	"github.com/waangzh/re-bookmarks/backend/internal/provider"
	"github.com/waangzh/re-bookmarks/backend/internal/resolver"
)

const (
	firecrawlBaseURL = "https://api.firecrawl.dev"
	jinaBaseURL      = "https://r.jina.ai"
	tavilyBaseURL    = "https://api.tavily.com"
	exaBaseURL       = "https://api.exa.ai"
)

func BuildProviders(config config.Config, client *http.Client) []resolver.Provider {
	providers := make([]resolver.Provider, 0,
		len(config.FirecrawlKeys)+len(config.JinaKeys)+len(config.TavilyKeys)+len(config.ExaKeys)+2,
	)
	for _, key := range config.FirecrawlKeys {
		providers = append(providers, provider.NewFirecrawlProvider(client, firecrawlBaseURL, key))
	}
	if len(config.JinaKeys) == 0 {
		providers = append(providers, provider.NewJinaProvider(client, jinaBaseURL, ""))
	} else {
		for _, key := range config.JinaKeys {
			providers = append(providers, provider.NewJinaProvider(client, jinaBaseURL, key))
		}
	}
	for _, key := range config.TavilyKeys {
		providers = append(providers, provider.NewTavilyProvider(client, tavilyBaseURL, key))
	}
	for _, key := range config.ExaKeys {
		providers = append(providers, provider.NewExaProvider(client, exaBaseURL, key))
	}
	providers = append(providers, provider.NewLocalProvider(client, 128*1024))
	return providers
}
