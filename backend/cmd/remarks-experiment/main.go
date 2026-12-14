package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/app"
	"github.com/waangzh/re-bookmarks/backend/internal/bookmarkhtml"
	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/config"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
	"github.com/waangzh/re-bookmarks/backend/internal/enrichment"
	"github.com/waangzh/re-bookmarks/backend/internal/hierarchy"
	"github.com/waangzh/re-bookmarks/backend/internal/resolver"
	"github.com/waangzh/re-bookmarks/backend/internal/security"
)

const experimentConcurrency = 2

type resolvedBookmark struct {
	record   bookmarkhtml.Record
	input    classifier.Input
	evidence domain.Evidence
}

type resolvedCacheItem struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Record        bookmarkhtml.Record `json:"record"`
	Input         classifier.Input    `json:"input"`
	Evidence      domain.Evidence     `json:"evidence"`
}

type knowledgeRecord struct {
	SchemaVersion   int                    `json:"schemaVersion"`
	ID              string                 `json:"id"`
	OriginalTitle   string                 `json:"originalTitle"`
	BookmarkTitle   string                 `json:"bookmarkTitle"`
	URL             string                 `json:"url"`
	CategoryPath    []string               `json:"categoryPath"`
	VisibleTags     []string               `json:"visibleTags"`
	Tags            []string               `json:"tags"`
	Summary         string                 `json:"summary"`
	Description     enrichment.Description `json:"description"`
	EvidenceSummary string                 `json:"evidenceSummary"`
	Evidence        domain.Evidence        `json:"evidence"`
	Classification  classifier.Result      `json:"classification"`
	Audit           classifier.AuditResult `json:"audit"`
	GeneratedBy     string                 `json:"generatedBy"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "experiment failed:", err)
		os.Exit(1)
	}
}

func run() error {
	inputPath := flag.String("input", "", "Netscape bookmark HTML input")
	firstOutput := flag.String("first-output", "", "classified first-group output")
	lastOutput := flag.String("last-output", "", "classified last-group output")
	firstKnowledge := flag.String("first-knowledge", "", "first-group knowledge JSONL output")
	lastKnowledge := flag.String("last-knowledge", "", "last-group knowledge JSONL output")
	rulesPath := flag.String("rules", "", "ReMarks classification rules JSON")
	hierarchyPath := flag.String("hierarchy", "", "original hierarchy Markdown")
	envPath := flag.String("env", "", "local backend environment file")
	count := flag.Int("count", 100, "number of bookmarks in each group")
	skipFetch := flag.Bool("skip-fetch", false, "classify from bookmark fields without fetching page evidence")
	cacheDir := flag.String("cache-dir", filepath.Join(os.TempDir(), "remarks-experiment-cache"), "resolved evidence cache directory")
	onlyGroup := flag.String("only", "both", "run first, last, or both groups")
	lastOffset := flag.Int("last-offset", 0, "skip this many bookmarks from the end before selecting the last group")
	flag.Parse()
	for name, value := range map[string]string{
		"input": *inputPath, "first-output": *firstOutput, "last-output": *lastOutput,
		"first-knowledge": *firstKnowledge, "last-knowledge": *lastKnowledge,
		"rules": *rulesPath, "hierarchy": *hierarchyPath, "env": *envPath,
	} {
		if value == "" {
			return fmt.Errorf("-%s is required", name)
		}
	}
	if *count < 1 {
		return errors.New("-count must be positive")
	}
	if *lastOffset < 0 {
		return errors.New("-last-offset cannot be negative")
	}
	if *onlyGroup != "first" && *onlyGroup != "last" && *onlyGroup != "both" {
		return errors.New("-only must be first, last, or both")
	}
	if err := loadEnvFile(*envPath); err != nil {
		return err
	}
	serviceConfig, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	if !serviceConfig.AIConfigured() {
		return errors.New("classification model is not configured")
	}

	records, err := readBookmarks(*inputPath)
	if err != nil {
		return err
	}
	if len(records) < *count*2 {
		return fmt.Errorf("input has %d bookmarks; need at least %d", len(records), *count*2)
	}
	firstGroup := append([]bookmarkhtml.Record(nil), records[:*count]...)
	lastGroup, err := selectFromEnd(records, *count, *lastOffset)
	if err != nil {
		return err
	}

	paths, err := readHierarchy(*hierarchyPath)
	if err != nil {
		return err
	}
	habitProfile, err := readHabitProfile(*rulesPath)
	if err != nil {
		return err
	}

	urlPolicy := security.NewURLPolicy(nil)
	providerClient := security.NewHTTPClient(urlPolicy, serviceConfig.HTTPTimeout)
	evidenceResolver := resolver.New(app.BuildProviders(serviceConfig, providerClient), urlPolicy)
	aiClient := classifier.NewOpenAICompatibleClient(
		&http.Client{Timeout: 90 * time.Second},
		serviceConfig.AIEndpoint,
		serviceConfig.AIAPIKey,
		serviceConfig.AIModel,
	)
	strategy := classifier.NewStrategy(aiClient)
	enrichmentClient := enrichment.NewOpenAIClient(
		&http.Client{Timeout: 120 * time.Second},
		serviceConfig.AIEndpoint,
		serviceConfig.AIAPIKey,
		"deepseek-v4.1-flash",
	)
	metadataGenerator := enrichment.NewGenerator(enrichmentClient)
	options := classifier.Options{
		AllowNestedFolders:     true,
		MaxNestingLevel:        4,
		MaxTopLevelFolders:     8,
		MaxSubfoldersPerFolder: 20,
		ExistingFolderPaths:    paths,
		HabitProfile:           habitProfile,
	}
	allowedPaths := pathSet(paths)
	validLeafPaths := leafPaths(paths)

	ctx := context.Background()
	if *onlyGroup == "first" || *onlyGroup == "both" {
		if err := runGroup(ctx, "前100", firstGroup, *firstOutput, *firstKnowledge, evidenceResolver, strategy, aiClient, metadataGenerator, options, allowedPaths, validLeafPaths, *skipFetch, *cacheDir); err != nil {
			return err
		}
	}
	if *onlyGroup == "last" || *onlyGroup == "both" {
		lastName := "后100"
		if *lastOffset > 0 {
			lastName = fmt.Sprintf("倒数%d到%d", *lastOffset+*count, *lastOffset+1)
		}
		if err := runGroup(ctx, lastName, lastGroup, *lastOutput, *lastKnowledge, evidenceResolver, strategy, aiClient, metadataGenerator, options, allowedPaths, validLeafPaths, *skipFetch, *cacheDir); err != nil {
			return err
		}
	}
	return nil
}

func selectFromEnd(records []bookmarkhtml.Record, count, offset int) ([]bookmarkhtml.Record, error) {
	if count < 1 {
		return nil, errors.New("count must be positive")
	}
	if offset < 0 {
		return nil, errors.New("offset cannot be negative")
	}
	end := len(records) - offset
	start := end - count
	if start < 0 || end < 0 || end > len(records) {
		return nil, fmt.Errorf("cannot select %d bookmarks with end offset %d from %d records", count, offset, len(records))
	}
	return append([]bookmarkhtml.Record(nil), records[start:end]...), nil
}

func runGroup(
	ctx context.Context,
	name string,
	records []bookmarkhtml.Record,
	outputPath string,
	knowledgePath string,
	evidenceResolver *resolver.Resolver,
	strategy *classifier.Strategy,
	auditClient *classifier.OpenAICompatibleClient,
	metadataGenerator *enrichment.Generator,
	options classifier.Options,
	allowedPaths map[string]struct{},
	validLeafPaths [][]string,
	skipFetch bool,
	cacheDir string,
) error {
	if valid, err := outputHasCount(outputPath, len(records)); err == nil && valid && jsonlHasCount(knowledgePath, len(records)) {
		fmt.Fprintf(os.Stderr, "%s：输出已存在且包含 %d 条书签，跳过\n", name, len(records))
		return nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	var resolved []resolvedBookmark
	if skipFetch {
		resolved = unresolvedGroup(records, name)
	} else {
		var err error
		resolved, err = loadOrResolveGroup(ctx, records, evidenceResolver, name, cacheDir)
		if err != nil {
			return err
		}
	}
	inputs := make([]classifier.Input, len(resolved))
	for index := range resolved {
		inputs[index] = resolved[index].input
	}
	fmt.Fprintf(os.Stderr, "%s：开始分类\n", name)
	results, err := strategy.Classify(ctx, inputs, options)
	if err != nil {
		return fmt.Errorf("classify %s: %w", name, err)
	}
	resultByID := make(map[string]classifier.Result, len(results))
	for _, result := range results {
		resultByID[result.ID] = result
	}

	categoryByID := make(map[string][]string, len(resolved))
	for _, item := range resolved {
		result, exists := resultByID[item.input.ID]
		categoryPath := []string{"📥 收件箱", "待人工整理"}
		if exists && result.Decision != classifier.DecisionDefer {
			if _, allowed := allowedPaths[pathKey(result.CategoryPath)]; allowed {
				categoryPath = result.CategoryPath
			}
		}
		categoryByID[item.input.ID] = categoryPath
	}

	fmt.Fprintf(os.Stderr, "%s：开始独立审核最终路径\n", name)
	auditByID := auditClassifications(ctx, auditClient, resolved, categoryByID, validLeafPaths)

	fmt.Fprintf(os.Stderr, "%s：开始生成标题、描述和标签\n", name)
	generatedByID := make(map[string]enrichment.Result, len(resolved))
	for start := 0; start < len(resolved); start += 10 {
		end := min(start+10, len(resolved))
		batchInputs := make([]enrichment.Input, 0, end-start)
		for _, item := range resolved[start:end] {
			batchInputs = append(batchInputs, enrichment.Input{
				ID:                  item.input.ID,
				OriginalTitle:       item.record.Title,
				URL:                 item.record.URL,
				CategoryPath:        categoryByID[item.input.ID],
				EvidenceTitle:       item.evidence.Title,
				EvidenceDescription: item.evidence.Description,
				SearchDescription:   item.evidence.SearchDescription,
				EvidenceContent:     item.evidence.Content,
			})
		}
		generated, err := metadataGenerator.Generate(ctx, batchInputs)
		if err != nil {
			return fmt.Errorf("enrich %s items %d-%d: %w", name, start+1, end, err)
		}
		for _, item := range generated {
			generatedByID[item.ID] = item
		}
	}

	classified := make([]bookmarkhtml.ClassifiedRecord, 0, len(resolved))
	knowledge := make([]knowledgeRecord, 0, len(resolved))
	for _, item := range resolved {
		generated := generatedByID[item.input.ID]
		description := formatBookmarkDescription(generated.Description, generated.Tags)
		classified = append(classified, bookmarkhtml.ClassifiedRecord{
			Record:        item.record,
			BookmarkTitle: generated.BookmarkTitle,
			VisibleTags:   generated.VisibleTags,
			Tags:          generated.Tags,
			Description:   description,
			CategoryPath:  categoryByID[item.input.ID],
			Provider:      string(item.evidence.Provider),
			ContentHash:   item.evidence.ContentHash,
		})
		knowledge = append(knowledge, knowledgeRecord{
			SchemaVersion:   1,
			ID:              item.input.ID,
			OriginalTitle:   item.record.Title,
			BookmarkTitle:   generated.BookmarkTitle,
			URL:             item.record.URL,
			CategoryPath:    categoryByID[item.input.ID],
			VisibleTags:     generated.VisibleTags,
			Tags:            generated.Tags,
			Summary:         generated.Summary,
			Description:     generated.Description,
			EvidenceSummary: generated.EvidenceSummary,
			Evidence:        item.evidence,
			Classification:  resultByID[item.input.ID],
			Audit:           auditByID[item.input.ID],
			GeneratedBy:     "deepseek-v4.1-flash",
		})
	}
	if err := writeKnowledgeJSONL(knowledgePath, knowledge); err != nil {
		return err
	}
	if err := writeOutput(outputPath, "ReMarks 分类实验 - "+name, classified); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%s：已写入 %s\n", name, outputPath)
	return nil
}

func auditClassifications(
	ctx context.Context,
	client *classifier.OpenAICompatibleClient,
	resolved []resolvedBookmark,
	categoryByID map[string][]string,
	validLeafPaths [][]string,
) map[string]classifier.AuditResult {
	resultsByID := make(map[string]classifier.AuditResult, len(resolved))
	for start := 0; start < len(resolved); start += 10 {
		end := min(start+10, len(resolved))
		batch := make([]classifier.AuditInput, 0, end-start)
		for _, item := range resolved[start:end] {
			batch = append(batch, classifier.AuditInput{Input: item.input, FinalPath: categoryByID[item.input.ID]})
		}
		results, err := client.AuditBatch(ctx, batch, validLeafPaths)
		if err != nil {
			results, err = client.AuditBatch(ctx, batch, validLeafPaths)
		}
		if err != nil {
			for _, item := range resolved[start:end] {
				resultsByID[item.input.ID] = classifier.AuditResult{
					ID:      item.input.ID,
					Verdict: classifier.AuditUncertain,
					Reason:  "独立审核服务未返回有效结果",
				}
			}
			continue
		}
		for _, result := range results {
			resultsByID[result.ID] = result
		}
	}
	return resultsByID
}

func jsonlHasCount(path string, expected int) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	count := 0
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) != "" {
			count++
		}
	}
	return scanner.Err() == nil && count == expected
}

func outputHasCount(path string, expected int) (bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	records, err := bookmarkhtml.Parse(file)
	if err != nil {
		return false, err
	}
	return len(records) == expected, nil
}

func loadOrResolveGroup(
	ctx context.Context,
	records []bookmarkhtml.Record,
	evidenceResolver *resolver.Resolver,
	name string,
	cacheDir string,
) ([]resolvedBookmark, error) {
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, err
	}
	cachePath := filepath.Join(cacheDir, fmt.Sprintf("%s-%d-v2.json", name, len(records)))
	if cached, err := readResolvedCache(cachePath, len(records)); err == nil {
		fmt.Fprintf(os.Stderr, "%s：复用抓取缓存 %s\n", name, cachePath)
		return cached, nil
	}
	fmt.Fprintf(os.Stderr, "%s：开始抓取 %d 条书签\n", name, len(records))
	resolved := resolveGroup(ctx, records, evidenceResolver, name)
	if err := writeResolvedCache(cachePath, resolved); err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "%s：抓取缓存已写入 %s\n", name, cachePath)
	return resolved, nil
}

func readResolvedCache(path string, expected int) ([]resolvedBookmark, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var cached []resolvedCacheItem
	if err := json.NewDecoder(file).Decode(&cached); err != nil {
		return nil, err
	}
	if len(cached) != expected {
		return nil, errors.New("resolved cache size does not match")
	}
	resolved := make([]resolvedBookmark, len(cached))
	for index, item := range cached {
		if item.SchemaVersion != 2 {
			return nil, errors.New("resolved cache schema is outdated")
		}
		bookmark := domain.Bookmark{ID: item.Input.ID, URL: item.Record.URL, Path: item.Record.Path}
		evidence := item.Evidence
		var resolveErr error
		if !evidence.MatchesRequestedURL(bookmark.URL) {
			resolveErr = errors.New("cached search evidence URL does not match bookmark")
			evidence = domain.Evidence{}
		}
		input := classificationInput(bookmark, evidence, resolveErr)
		if resolveErr == nil && !input.Metadata.Available && item.Input.Metadata != nil {
			input.Metadata.Reason = item.Input.Metadata.Reason
		}
		resolved[index] = resolvedBookmark{record: item.Record, input: input, evidence: evidence}
	}
	return resolved, nil
}

func writeResolvedCache(path string, resolved []resolvedBookmark) error {
	cached := make([]resolvedCacheItem, len(resolved))
	for index, item := range resolved {
		cached[index] = resolvedCacheItem{SchemaVersion: 2, Record: item.record, Input: item.input, Evidence: item.evidence}
	}
	tempPath := path + ".tmp"
	file, err := os.OpenFile(tempPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	encodeErr := json.NewEncoder(file).Encode(cached)
	closeErr := file.Close()
	if encodeErr != nil {
		return encodeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tempPath, path)
}

func unresolvedGroup(records []bookmarkhtml.Record, name string) []resolvedBookmark {
	resolved := make([]resolvedBookmark, len(records))
	for index, record := range records {
		bookmark := domain.Bookmark{ID: fmt.Sprintf("%s-%03d", name, index+1), Title: record.Title, URL: record.URL, Path: record.Path}
		resolved[index] = resolvedBookmark{
			record: record,
			input:  classificationInput(bookmark, domain.Evidence{}, errors.New("page evidence intentionally skipped")),
		}
	}
	return resolved
}

func resolveGroup(ctx context.Context, records []bookmarkhtml.Record, evidenceResolver *resolver.Resolver, name string) []resolvedBookmark {
	resolved := make([]resolvedBookmark, len(records))
	jobs := make(chan int)
	var completed atomic.Int64
	var workers sync.WaitGroup
	for worker := 0; worker < experimentConcurrency; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				record := records[index]
				bookmark := domain.Bookmark{ID: fmt.Sprintf("%s-%03d", name, index+1), Title: record.Title, URL: record.URL, Path: record.Path}
				resolution, err := evidenceResolver.Resolve(ctx, bookmark)
				if !resolution.Evidence.MatchesRequestedURL(bookmark.URL) {
					err = errors.New("search evidence URL does not match bookmark")
					resolution.Evidence = domain.Evidence{}
				}
				resolved[index] = resolvedBookmark{record: record, input: classificationInput(bookmark, resolution.Evidence, err), evidence: resolution.Evidence}
				current := completed.Add(1)
				if current%10 == 0 || current == int64(len(records)) {
					fmt.Fprintf(os.Stderr, "%s：抓取进度 %d/%d\n", name, current, len(records))
				}
			}
		}()
	}
	for index := range records {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	return resolved
}

func classificationInput(bookmark domain.Bookmark, evidence domain.Evidence, resolveErr error) classifier.Input {
	input := classifier.Input{
		ID:           bookmark.ID,
		Domain:       domainName(bookmark.URL),
		SanitizedURL: sanitizedURL(bookmark.URL),
		Metadata: &classifier.InputMetadata{
			Available:   resolveErr == nil && evidence.Usable(),
			Title:       evidence.Title,
			Description: firstNonEmpty(evidence.Description, evidence.SearchDescription, evidence.ClassificationExcerpt()),
			Excerpt:     evidence.ClassificationExcerpt(),
			SiteName:    evidence.SiteName,
			FinalURL:    evidence.FinalURL,
			HTTPStatus:  evidence.StatusCode,
		},
	}
	if resolveErr != nil {
		input.Metadata.Reason = resolveErr.Error()
	}
	return input
}

func readBookmarks(path string) ([]bookmarkhtml.Record, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return bookmarkhtml.Parse(file)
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

func mergePaths(paths [][]string, records []bookmarkhtml.Record) [][]string {
	seen := pathSet(paths)
	for _, record := range records {
		if len(record.Path) == 0 {
			continue
		}
		key := pathKey(record.Path)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		paths = append(paths, append([]string(nil), record.Path...))
	}
	return paths
}

func pathSet(paths [][]string) map[string]struct{} {
	set := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		set[pathKey(path)] = struct{}{}
	}
	return set
}

func leafPaths(paths [][]string) [][]string {
	parents := make(map[string]struct{})
	for _, path := range paths {
		for index := 0; index < len(path); index++ {
			parents[pathKey(path[:index])] = struct{}{}
		}
	}
	var leaves [][]string
	for _, path := range paths {
		if _, isParent := parents[pathKey(path)]; !isParent {
			leaves = append(leaves, append([]string(nil), path...))
		}
	}
	return leaves
}

func pathKey(path []string) string { return strings.Join(path, "\x00") }

func domainName(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
}

func sanitizedURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func writeOutput(path, title string, records []bookmarkhtml.ClassifiedRecord) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	return bookmarkhtml.Write(file, title, records)
}

func writeKnowledgeJSONL(path string, records []knowledgeRecord) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(file)
	encoder := json.NewEncoder(writer)
	for _, record := range records {
		if err := encoder.Encode(record); err != nil {
			_ = file.Close()
			return err
		}
	}
	if err := writer.Flush(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func formatBookmarkDescription(description enrichment.Description, tags []string) string {
	lines := []string{
		"【功能】" + strings.TrimSpace(description.Function),
		"【场景】" + strings.TrimSpace(description.Scenario),
		"【平台】" + strings.Join(description.Platform, " | "),
		"【标签】" + strings.Join(tags, ","),
	}
	if notes := strings.TrimSpace(description.Notes); notes != "" {
		lines = append(lines, "【备注】"+notes)
	}
	return strings.Join(lines, "\n")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
