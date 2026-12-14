package app

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/config"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestBuildProvidersKeepsConfiguredTierOrder(t *testing.T) {
	providers := BuildProviders(config.Config{
		FirecrawlKeys: []string{"fire-one", "fire-two"},
		JinaKeys:      []string{"jina-one"},
		TavilyKeys:    []string{"tavily-one"},
		ExaKeys:       []string{"exa-one"},
	}, http.DefaultClient)

	var names []domain.ProviderName
	for _, provider := range providers {
		names = append(names, provider.Name())
	}
	want := []domain.ProviderName{
		domain.ProviderFirecrawl,
		domain.ProviderFirecrawl,
		domain.ProviderJina,
		domain.ProviderTavily,
		domain.ProviderExa,
		domain.ProviderLocal,
	}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("provider order = %v, want %v", names, want)
	}
}

func TestBuildProvidersIncludesAnonymousJinaWhenNoKeyConfigured(t *testing.T) {
	providers := BuildProviders(config.Config{}, http.DefaultClient)
	var names []domain.ProviderName
	for _, provider := range providers {
		names = append(names, provider.Name())
	}
	if !reflect.DeepEqual(names, []domain.ProviderName{domain.ProviderJina, domain.ProviderLocal}) {
		t.Fatalf("provider order = %v", names)
	}
}
