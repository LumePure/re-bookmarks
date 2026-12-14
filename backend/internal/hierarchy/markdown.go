package hierarchy

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

func ParseMarkdownTree(reader io.Reader) ([][]string, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	inTree := false
	var current []string
	var paths [][]string
	seen := make(map[string]struct{})

	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), " \t\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## 三、") {
			inTree = true
			continue
		}
		if inTree && strings.HasPrefix(trimmed, "## ") {
			break
		}
		if !inTree || trimmed == "" || strings.HasPrefix(trimmed, "```") {
			continue
		}

		markerIndex := treeMarkerIndex(line)
		if markerIndex < 0 {
			if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "|") {
				continue
			}
			name := cleanFolderName(trimmed)
			if name == "" {
				continue
			}
			current = []string{name}
			paths = appendUniquePath(paths, seen, current)
			continue
		}

		prefix := line[:markerIndex]
		name := cleanFolderName(strings.TrimSpace(line[markerIndex+len("├──"):]))
		if strings.Contains(line[markerIndex:], "└──") {
			name = cleanFolderName(strings.TrimSpace(line[markerIndex+len("└──"):]))
		}
		if name == "" || len(current) == 0 {
			continue
		}
		depth := utf8.RuneCountInString(prefix)/4 + 1
		parentLength := depth
		if parentLength > len(current) {
			parentLength = len(current)
		}
		path := append(append([]string(nil), current[:parentLength]...), name)
		current = path
		paths = appendUniquePath(paths, seen, path)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, errors.New("folder hierarchy section was not found")
	}
	return paths, nil
}

func treeMarkerIndex(line string) int {
	left := strings.Index(line, "├──")
	right := strings.Index(line, "└──")
	if left < 0 {
		return right
	}
	if right < 0 || left < right {
		return left
	}
	return right
}

func cleanFolderName(value string) string {
	if index := strings.Index(value, "（"); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}

func appendUniquePath(paths [][]string, seen map[string]struct{}, path []string) [][]string {
	key := strings.Join(path, "\x00")
	if _, exists := seen[key]; exists {
		return paths
	}
	seen[key] = struct{}{}
	return append(paths, append([]string(nil), path...))
}
