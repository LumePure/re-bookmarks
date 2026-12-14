package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/bookmarkhtml"
	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/config"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
	"github.com/waangzh/re-bookmarks/backend/internal/hierarchy"
)

const benchmarkBatchSize = 10

type cacheItem struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Record        bookmarkhtml.Record `json:"record"`
	Input         classifier.Input    `json:"input"`
	Evidence      domain.Evidence     `json:"evidence"`
}

type benchmarkInput struct {
	ID       string           `json:"id"`
	Title    string           `json:"title"`
	URL      string           `json:"url"`
	Input    classifier.Input `json:"input"`
	Evidence domain.Evidence  `json:"evidence"`
}

type modelRow struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	URL          string   `json:"url"`
	Decision     string   `json:"decision,omitempty"`
	CategoryPath []string `json:"categoryPath"`
	Confidence   float64  `json:"confidence"`
	Reason       string   `json:"reason,omitempty"`
	Error        string   `json:"error,omitempty"`
}

type modelSummary struct {
	Model          string `json:"model"`
	Status         string `json:"status"`
	Rows           int    `json:"rows"`
	Classified     int    `json:"classified"`
	Failed         int    `json:"failed"`
	ElapsedSeconds int64  `json:"elapsedSeconds"`
	Error          string `json:"error,omitempty"`
}

type pairAgreement struct {
	Left          string  `json:"left"`
	Right         string  `json:"right"`
	Compared      int     `json:"compared"`
	ExactMatches  int     `json:"exactMatches"`
	AgreementRate float64 `json:"agreementRate"`
}

type benchmarkSummary struct {
	GeneratedAt      time.Time       `json:"generatedAt"`
	Seed             string          `json:"seed"`
	SampleSize       int             `json:"sampleSize"`
	SourceCacheFiles []string        `json:"sourceCacheFiles"`
	Models           []modelSummary  `json:"models"`
	PairAgreement    []pairAgreement `json:"pairAgreement"`
	Note             string          `json:"note"`
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("value cannot be empty")
	}
	*s = append(*s, strings.TrimSpace(value))
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "benchmark failed:", err)
		os.Exit(1)
	}
}

func run() error {
	var cachePaths stringList
	flag.Var(&cachePaths, "cache", "resolved evidence cache JSON; repeat for multiple caches")
	rulesPath := flag.String("rules", "", "classification rules JSON")
	hierarchyPath := flag.String("hierarchy", "", "classification hierarchy Markdown")
	envPath := flag.String("env", "", "backend environment file")
	outDir := flag.String("out-dir", "", "benchmark output directory")
	models := flag.String("models", "gemini-3.8-flash,deepseek-v4.1-flash,glm-5.3-flash,grok-4.6,minimax-m3,qwen3.7-plus,gpt-5.4-mini,mimo-v2.5", "comma-separated model IDs")
	seed := flag.String("seed", "remarks-20260921", "deterministic sample seed")
	sampleSize := flag.Int("sample-size", 50, "number of benchmark inputs")
	flag.Parse()
	for name, value := range map[string]string{
		"rules": *rulesPath, "hierarchy": *hierarchyPath, "env": *envPath, "out-dir": *outDir,
	} {
		if value == "" {
			return fmt.Errorf("-%s is required", name)
		}
	}
	if len(cachePaths) == 0 {
		return errors.New("at least one -cache is required")
	}
	if *sampleSize < 1 {
		return errors.New("-sample-size must be positive")
	}
	if err := loadEnvFile(*envPath); err != nil {
		return err
	}
	serviceConfig, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	paths, err := readHierarchy(*hierarchyPath)
	if err != nil {
		return err
	}
	profile, err := readHabitProfile(*rulesPath)
	if err != nil {
		return err
	}
	all, err := loadCacheInputs(cachePaths)
	if err != nil {
		return err
	}
	sample := selectSample(all, *sampleSize, *seed)
	if len(sample) < *sampleSize {
		return fmt.Errorf("only %d unique cached inputs available, need %d", len(sample), *sampleSize)
	}
	if err := os.MkdirAll(*outDir, 0o700); err != nil {
		return err
	}
	if err := writeJSONLines(filepath.Join(*outDir, "sample.jsonl"), sample); err != nil {
		return err
	}

	allowed := pathSet(paths)
	options := classifier.Options{
		AllowNestedFolders:     true,
		MaxNestingLevel:        4,
		MaxTopLevelFolders:     8,
		MaxSubfoldersPerFolder: 20,
		ExistingFolderPaths:    paths,
		HabitProfile:           profile,
	}
	modelNames := uniqueModels(strings.Split(*models, ","))
	results := make(map[string][]modelRow, len(modelNames))
	summaries := make([]modelSummary, 0, len(modelNames))
	for _, model := range modelNames {
		fmt.Fprintf(os.Stderr, "model %s: start\n", model)
		started := time.Now()
		var levelClient classifier.LevelClassifier
		if strings.HasPrefix(model, "typesafe:") {
			levelClient = classifier.NewTypeSafeClient(
				&http.Client{Timeout: 120 * time.Second},
				"",
				os.Getenv("TYPESAFE_API_KEY"),
				strings.TrimPrefix(model, "typesafe:"),
			)
		} else {
			levelClient = classifier.NewOpenAICompatibleClient(&http.Client{Timeout: 120 * time.Second}, serviceConfig.AIEndpoint, serviceConfig.AIAPIKey, model)
		}
		strategy := classifier.NewStrategy(levelClient)
		rows, err := classifyModel(context.Background(), sample, strategy, options, allowed)
		summary := modelSummary{Model: model, Rows: len(sample), ElapsedSeconds: int64(time.Since(started).Round(time.Second) / time.Second)}
		if err != nil {
			summary.Status = "failed"
			summary.Error = err.Error()
			summary.Failed = len(sample)
			rows = ensureFailedRows(sample, rows, err)
		} else {
			summary.Status = "ok"
			for _, row := range rows {
				if row.Error == "" && len(row.CategoryPath) > 0 {
					summary.Classified++
				} else {
					summary.Failed++
				}
			}
		}
		results[model] = rows
		if err := writeJSONLines(filepath.Join(*outDir, "model-"+safeName(model)+".jsonl"), rows); err != nil {
			return err
		}
		summaries = append(summaries, summary)
		fmt.Fprintf(os.Stderr, "model %s: %s\n", model, summary.Status)
	}

	pairs := agreement(results, modelNames, len(sample))
	summary := benchmarkSummary{
		GeneratedAt:      time.Now().UTC(),
		Seed:             *seed,
		SampleSize:       len(sample),
		SourceCacheFiles: append([]string(nil), cachePaths...),
		Models:           summaries,
		PairAgreement:    pairs,
		Note:             "Agreement is exact final-path agreement among successfully classified rows; it is not ground-truth accuracy.",
	}
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(*outDir, "summary.json"), append(data, '\n'), 0o600)
}

func classifyModel(ctx context.Context, sample []benchmarkInput, strategy *classifier.Strategy, options classifier.Options, allowed map[string]struct{}) ([]modelRow, error) {
	inputs := make([]classifier.Input, len(sample))
	for index := range sample {
		inputs[index] = sample[index].Input
	}
	results, err := strategy.Classify(ctx, inputs, options)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]classifier.Result, len(results))
	for _, result := range results {
		byID[result.ID] = result
	}
	rows := make([]modelRow, 0, len(sample))
	for _, item := range sample {
		result, ok := byID[item.ID]
		if !ok {
			rows = append(rows, modelRow{ID: item.ID, Title: item.Title, URL: item.URL, Error: "model returned no row"})
			continue
		}
		if _, ok := allowed[pathKey(result.CategoryPath)]; !ok || result.Decision == classifier.DecisionDefer {
			rows = append(rows, modelRow{ID: item.ID, Title: item.Title, URL: item.URL, Decision: string(result.Decision), CategoryPath: result.CategoryPath, Confidence: result.Confidence, Reason: result.Reason, Error: "deferred or invalid leaf path"})
			continue
		}
		rows = append(rows, modelRow{ID: item.ID, Title: item.Title, URL: item.URL, Decision: string(result.Decision), CategoryPath: result.CategoryPath, Confidence: result.Confidence, Reason: result.Reason})
	}
	return rows, nil
}

func ensureFailedRows(sample []benchmarkInput, rows []modelRow, err error) []modelRow {
	byID := make(map[string]modelRow, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, item := range sample {
		if _, ok := byID[item.ID]; !ok {
			byID[item.ID] = modelRow{ID: item.ID, Title: item.Title, URL: item.URL, Error: err.Error()}
		}
	}
	out := make([]modelRow, 0, len(sample))
	for _, item := range sample {
		out = append(out, byID[item.ID])
	}
	return out
}

func loadCacheInputs(paths []string) ([]benchmarkInput, error) {
	seen := make(map[string]struct{})
	var inputs []benchmarkInput
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		var items []cacheItem
		err = json.NewDecoder(file).Decode(&items)
		_ = file.Close()
		if err != nil {
			return nil, fmt.Errorf("read cache %s: %w", path, err)
		}
		for _, item := range items {
			if item.SchemaVersion != 2 {
				continue
			}
			key := item.Record.URL
			if key == "" {
				key = item.Input.ID
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			inputs = append(inputs, benchmarkInput{ID: item.Input.ID, Title: item.Record.Title, URL: item.Record.URL, Input: inputWithCachedEvidence(item.Input, item.Evidence, item.Record.URL), Evidence: item.Evidence})
		}
	}
	return inputs, nil
}

// Older resolved caches may have a persisted body but no classifier excerpt.
// Refresh the AI-facing metadata from the frozen evidence without refetching.
func inputWithCachedEvidence(input classifier.Input, evidence domain.Evidence, bookmarkURL string) classifier.Input {
	metadata := classifier.InputMetadata{}
	if input.Metadata != nil {
		metadata = *input.Metadata
	}
	metadata.Available = evidence.Usable() && evidence.MatchesRequestedURL(bookmarkURL)
	metadata.Excerpt = evidence.ClassificationExcerpt()
	if metadata.Title == "" {
		metadata.Title = evidence.Title
	}
	if metadata.Description == "" {
		metadata.Description = evidence.Description
		if metadata.Description == "" {
			metadata.Description = evidence.SearchDescription
		}
	}
	if metadata.FinalURL == "" {
		metadata.FinalURL = evidence.FinalURL
	}
	metadata.HTTPStatus = evidence.StatusCode
	if metadata.Available {
		metadata.Reason = ""
	} else {
		metadata.Excerpt = ""
		metadata.Description = ""
		metadata.Title = ""
		metadata.SiteName = ""
		metadata.FinalURL = ""
		metadata.Reason = "cached webpage evidence unavailable or refers to another URL"
	}
	input.Metadata = &metadata
	return input
}
func selectSample(inputs []benchmarkInput, count int, seed string) []benchmarkInput {
	type scored struct {
		score string
		item  benchmarkInput
	}
	scoredInputs := make([]scored, 0, len(inputs))
	for _, item := range inputs {
		hash := sha256.Sum256([]byte(seed + "\x00" + item.URL))
		scoredInputs = append(scoredInputs, scored{score: hex.EncodeToString(hash[:]), item: item})
	}
	sort.SliceStable(scoredInputs, func(i, j int) bool { return scoredInputs[i].score < scoredInputs[j].score })
	if count > len(scoredInputs) {
		count = len(scoredInputs)
	}
	out := make([]benchmarkInput, count)
	for index := range out {
		out[index] = scoredInputs[index].item
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	return out
}

func agreement(results map[string][]modelRow, models []string, sampleSize int) []pairAgreement {
	var pairs []pairAgreement
	for i := 0; i < len(models); i++ {
		for j := i + 1; j < len(models); j++ {
			leftRows, rightRows := results[models[i]], results[models[j]]
			left := make(map[string]modelRow, len(leftRows))
			right := make(map[string]modelRow, len(rightRows))
			for _, row := range leftRows {
				left[row.ID] = row
			}
			for _, row := range rightRows {
				right[row.ID] = row
			}
			matches, compared := 0, 0
			for id, a := range left {
				b, ok := right[id]
				if !ok || a.Error != "" || b.Error != "" {
					continue
				}
				compared++
				if pathKey(a.CategoryPath) == pathKey(b.CategoryPath) {
					matches++
				}
			}
			rate := 0.0
			if compared > 0 {
				rate = float64(matches) / float64(compared)
			}
			pairs = append(pairs, pairAgreement{Left: models[i], Right: models[j], Compared: compared, ExactMatches: matches, AgreementRate: rate})
		}
	}
	_ = sampleSize
	return pairs
}

func writeJSONLines(path string, values any) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	switch typed := values.(type) {
	case []benchmarkInput:
		for _, value := range typed {
			if err := encoder.Encode(value); err != nil {
				return err
			}
		}
	case []modelRow:
		for _, value := range typed {
			if err := encoder.Encode(value); err != nil {
				return err
			}
		}
	default:
		return errors.New("unsupported JSONL value type")
	}
	return nil
}

func readHierarchy(path string) ([][]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return hierarchy.ParseMarkdownTree(file)
}

func readHabitProfile(path string) (*classifier.HabitProfile, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var payload struct {
		Profile classifier.HabitProfile `json:"profile"`
	}
	if err := json.NewDecoder(file).Decode(&payload); err != nil {
		return nil, err
	}
	return &payload.Profile, nil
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

func pathSet(paths [][]string) map[string]struct{} {
	set := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		set[pathKey(path)] = struct{}{}
	}
	return set
}

func pathKey(path []string) string { return strings.Join(path, "\x00") }

func uniqueModels(values []string) []string {
	seen := make(map[string]struct{})
	var models []string
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		models = append(models, value)
	}
	return models
}

func safeName(model string) string {
	var builder strings.Builder
	for _, r := range model {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			builder.WriteRune(r)
		} else {
			builder.WriteRune('_')
		}
	}
	return builder.String()
}
