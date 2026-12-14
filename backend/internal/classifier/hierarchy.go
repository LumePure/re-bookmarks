package classifier

import (
	"errors"
	"strings"
)

type categoryHierarchy struct {
	children map[string][]string
}

func newCategoryHierarchy(paths [][]string) (*categoryHierarchy, error) {
	hierarchy := &categoryHierarchy{children: make(map[string][]string)}
	for _, rawPath := range paths {
		path := cleanCategoryPath(rawPath)
		for index, child := range path {
			parent := path[:index]
			key := pathKey(parent)
			if !containsString(hierarchy.children[key], child) {
				hierarchy.children[key] = append(hierarchy.children[key], child)
			}
		}
	}
	if len(hierarchy.children[""]) == 0 {
		return nil, errors.New("classification hierarchy has no root categories")
	}
	return hierarchy, nil
}

func (h *categoryHierarchy) Children(parent []string) []string {
	return append([]string(nil), h.children[pathKey(parent)]...)
}

func (h *categoryHierarchy) IsLeaf(path []string) bool {
	return len(path) > 0 && len(h.children[pathKey(path)]) == 0
}

func pathKey(path []string) string {
	return strings.Join(path, "\x00")
}

func containsString(values []string, candidate string) bool {
	for _, value := range values {
		if value == candidate {
			return true
		}
	}
	return false
}
