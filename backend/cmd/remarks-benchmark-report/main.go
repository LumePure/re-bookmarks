package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type row struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	URL          string   `json:"url"`
	CategoryPath []string `json:"categoryPath"`
	Confidence   float64  `json:"confidence"`
	Error        string   `json:"error"`
}

type modelStats struct {
	Model         string  `json:"model"`
	Count         int     `json:"count"`
	Classified    int     `json:"classified"`
	Failed        int     `json:"failed"`
	AvgConfidence float64 `json:"avgConfidence"`
	MinConfidence float64 `json:"minConfidence"`
	BelowHalf     int     `json:"belowHalf"`
}

type agreement struct {
	Left          string  `json:"left"`
	Right         string  `json:"right"`
	Compared      int     `json:"compared"`
	ExactMatches  int     `json:"exactMatches"`
	AgreementRate float64 `json:"agreementRate"`
}

type disputed struct {
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	URL           string            `json:"url"`
	Paths         map[string]string `json:"paths"`
	Distinct      int               `json:"distinctPaths"`
	MinConfidence float64           `json:"minConfidence"`
}

type report struct {
	Models       []modelStats `json:"models"`
	Agreement    []agreement  `json:"agreement"`
	MostDisputed []disputed   `json:"mostDisputed"`
	Note         string       `json:"note"`
}

func main() {
	dir := flag.String("dir", "", "benchmark output directory")
	models := flag.String("models", "", "comma-separated model file suffixes")
	flag.Parse()
	if *dir == "" || *models == "" {
		fmt.Fprintln(os.Stderr, "-dir and -models are required")
		os.Exit(2)
	}
	if err := run(*dir, strings.Split(*models, ",")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir string, names []string) error {
	rowsByModel := map[string]map[string]row{}
	var stats []modelStats
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		rows, err := readRows(filepath.Join(dir, "model-"+name+".jsonl"))
		if err != nil {
			return err
		}
		byID := map[string]row{}
		stat := modelStats{Model: name, Count: len(rows), MinConfidence: 1}
		for _, item := range rows {
			byID[item.ID] = item
			if item.Error == "" && len(item.CategoryPath) > 0 {
				stat.Classified++
			} else {
				stat.Failed++
			}
			stat.AvgConfidence += item.Confidence
			if item.Confidence < stat.MinConfidence {
				stat.MinConfidence = item.Confidence
			}
			if item.Confidence < 0.5 {
				stat.BelowHalf++
			}
		}
		if stat.Count > 0 {
			stat.AvgConfidence /= float64(stat.Count)
		}
		rowsByModel[name] = byID
		stats = append(stats, stat)
	}
	if len(rowsByModel) < 2 {
		return errors.New("need at least two models")
	}
	var pairs []agreement
	for i := 0; i < len(stats); i++ {
		for j := i + 1; j < len(stats); j++ {
			left, right := rowsByModel[stats[i].Model], rowsByModel[stats[j].Model]
			item := agreement{Left: stats[i].Model, Right: stats[j].Model}
			for id, a := range left {
				b, ok := right[id]
				if !ok || a.Error != "" || b.Error != "" {
					continue
				}
				item.Compared++
				if pathKey(a.CategoryPath) == pathKey(b.CategoryPath) {
					item.ExactMatches++
				}
			}
			if item.Compared > 0 {
				item.AgreementRate = float64(item.ExactMatches) / float64(item.Compared)
			}
			pairs = append(pairs, item)
		}
	}
	all := map[string]*disputed{}
	for model, rows := range rowsByModel {
		for id, item := range rows {
			d := all[id]
			if d == nil {
				d = &disputed{ID: id, Title: item.Title, URL: item.URL, Paths: map[string]string{}, MinConfidence: 1}
				all[id] = d
			}
			d.Paths[model] = strings.Join(item.CategoryPath, "/")
			if item.Confidence < d.MinConfidence {
				d.MinConfidence = item.Confidence
			}
		}
	}
	var disputes []disputed
	for _, d := range all {
		seen := map[string]struct{}{}
		for _, path := range d.Paths {
			seen[path] = struct{}{}
		}
		d.Distinct = len(seen)
		disputes = append(disputes, *d)
	}
	sort.Slice(disputes, func(i, j int) bool {
		if disputes[i].Distinct != disputes[j].Distinct {
			return disputes[i].Distinct > disputes[j].Distinct
		}
		return disputes[i].MinConfidence < disputes[j].MinConfidence
	})
	if len(disputes) > 20 {
		disputes = disputes[:20]
	}
	out := report{Models: stats, Agreement: pairs, MostDisputed: disputes, Note: "Exact-path agreement is not ground-truth accuracy. TypeSafe confidence is distribution concentration; LLM confidence is self-reported."}
	data, _ := json.MarshalIndent(out, "", "  ")
	return os.WriteFile(filepath.Join(dir, "comparison.json"), append(data, '\n'), 0o600)
}

func readRows(path string) ([]row, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []row
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for s.Scan() {
		var item row
		if err := json.Unmarshal(s.Bytes(), &item); err != nil {
			return nil, err
		}
		rows = append(rows, item)
	}
	return rows, s.Err()
}
func pathKey(path []string) string { return strings.Join(path, "\x00") }
