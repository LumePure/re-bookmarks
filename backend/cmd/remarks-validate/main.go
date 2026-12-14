package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/waangzh/re-bookmarks/backend/internal/bookmarkhtml"
	"github.com/waangzh/re-bookmarks/backend/internal/hierarchy"
)

func main() {
	bookmarksPath := flag.String("bookmarks", "", "classified bookmark HTML")
	hierarchyPath := flag.String("hierarchy", "", "classification hierarchy Markdown")
	flag.Parse()
	if *bookmarksPath == "" || *hierarchyPath == "" {
		fmt.Fprintln(os.Stderr, "-bookmarks and -hierarchy are required")
		os.Exit(2)
	}
	bookmarksFile, err := os.Open(*bookmarksPath)
	if err != nil {
		panic(err)
	}
	records, err := bookmarkhtml.Parse(bookmarksFile)
	_ = bookmarksFile.Close()
	if err != nil {
		panic(err)
	}
	hierarchyFile, err := os.Open(*hierarchyPath)
	if err != nil {
		panic(err)
	}
	paths, err := hierarchy.ParseMarkdownTree(hierarchyFile)
	_ = hierarchyFile.Close()
	if err != nil {
		panic(err)
	}
	children := make(map[string]bool)
	for _, path := range paths {
		for index := 0; index < len(path); index++ {
			children[pathKey(path[:index])] = true
		}
	}
	invalid := 0
	for _, record := range records {
		path := record.Path
		if len(path) > 0 && strings.HasPrefix(path[0], "ReMarks 分类实验") {
			path = path[1:]
		}
		if len(path) == 0 || children[pathKey(path)] {
			invalid++
		}
	}
	fmt.Printf("count=%d invalid_or_non_leaf=%d\n", len(records), invalid)
	if invalid > 0 {
		os.Exit(1)
	}
}

func pathKey(path []string) string { return strings.Join(path, "\x00") }
