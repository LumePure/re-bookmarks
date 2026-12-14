package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/app"
	"github.com/waangzh/re-bookmarks/backend/internal/bookmarkhtml"
	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/config"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
	"github.com/waangzh/re-bookmarks/backend/internal/resolver"
	"github.com/waangzh/re-bookmarks/backend/internal/security"
)

type sampleRow struct {
	ID       string           `json:"id"`
	Title    string           `json:"title"`
	URL      string           `json:"url"`
	Input    classifier.Input `json:"input"`
	Evidence domain.Evidence  `json:"evidence"`
}

type cacheRow struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Record        bookmarkhtml.Record `json:"record"`
	Input         classifier.Input    `json:"input"`
	Evidence      domain.Evidence     `json:"evidence"`
}

type repairRow struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Provider    string `json:"provider,omitempty"`
	EvidenceURL string `json:"evidenceUrl,omitempty"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "refetch failed:", err)
		os.Exit(1)
	}
}

func run() error {
	inputPath := flag.String("sample", "", "frozen 50-row benchmark sample JSONL")
	outPath := flag.String("out", "", "new schemaVersion=2 cache output; never overwrites")
	reportPath := flag.String("report", "", "new evidence repair report JSON")
	envPath := flag.String("env", "", "local backend env file")
	flag.Parse()
	if *inputPath == "" || *outPath == "" || *reportPath == "" || *envPath == "" {
		return errors.New("-sample, -out, -report, and -env are required")
	}
	if err := loadEnvFile(*envPath); err != nil {
		return err
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	policy := security.NewURLPolicy(nil)
	r := resolver.New(app.BuildProviders(cfg, security.NewHTTPClient(policy, cfg.HTTPTimeout)), policy)
	input, err := os.Open(*inputPath)
	if err != nil {
		return err
	}
	defer input.Close()
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	cache := make([]cacheRow, 0, 50)
	repairs := make([]repairRow, 0, 10)
	for scanner.Scan() {
		var item sampleRow
		if err := json.Unmarshal(scanner.Bytes(), &item); err != nil {
			return err
		}
		if item.ID == "" || item.URL == "" {
			return errors.New("sample contains an item without ID or URL")
		}
		if !item.Evidence.MatchesRequestedURL(item.URL) {
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			resolved, resolveErr := r.Resolve(ctx, domain.Bookmark{ID: item.ID, URL: item.URL})
			cancel()
			repair := repairRow{ID: item.ID, Status: "unavailable"}
			if resolveErr == nil && resolved.Evidence.Usable() && resolved.Evidence.MatchesRequestedURL(item.URL) {
				item.Evidence = resolved.Evidence
				repair.Status = "refreshed"
				repair.Provider = string(resolved.Evidence.Provider)
				repair.EvidenceURL = resolved.Evidence.EvidenceURL
			} else {
				item.Evidence = domain.Evidence{}
			}
			repairs = append(repairs, repair)
			fmt.Fprintf(os.Stderr, "%s: %s\n", item.ID, repair.Status)
		}
		cache = append(cache, cacheRow{
			SchemaVersion: 2,
			Record:        bookmarkhtml.Record{Title: item.Title, URL: item.URL},
			Input:         item.Input,
			Evidence:      item.Evidence,
		})
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if len(cache) == 0 {
		return errors.New("empty sample")
	}
	if err := writeExclusiveJSON(*outPath, cache); err != nil {
		return err
	}
	return writeExclusiveJSON(*reportPath, repairs)
}

func writeExclusiveJSON(path string, value any) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	return json.NewEncoder(file).Encode(value)
}

func loadEnvFile(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		if found {
			_ = os.Setenv(strings.TrimSpace(name), strings.TrimSpace(value))
		}
	}
	return scanner.Err()
}
