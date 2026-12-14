package provider

import (
	"net/url"
	"strings"
)

func relatedSearchResult(requestedURL, resultURL string) bool {
	host := normalizedHost(requestedURL)
	if host == "" || host != normalizedHost(resultURL) {
		return false
	}
	if host != "github.com" {
		return true
	}

	requestedPath := githubPathSegments(requestedURL)
	resultPath := githubPathSegments(resultURL)
	// GitHub hosts many unrelated projects. A repository link may match a
	// different page in that repository, but not another owner or repository.
	matchedSegments := len(requestedPath)
	if matchedSegments > 2 {
		matchedSegments = 2
	}
	if matchedSegments == 0 {
		return len(resultPath) == 0
	}
	if len(resultPath) < matchedSegments {
		return false
	}
	for i := 0; i < matchedSegments; i++ {
		if !strings.EqualFold(requestedPath[i], resultPath[i]) {
			return false
		}
	}
	return true
}

func normalizedHost(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
}

func githubPathSegments(rawURL string) []string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	path := strings.Trim(parsed.Path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}
