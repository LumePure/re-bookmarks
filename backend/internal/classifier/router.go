package classifier

import "errors"

type PromptRouter struct {
	hierarchy *categoryHierarchy
	profile   *HabitProfile
}

func NewPromptRouter(paths [][]string, profile *HabitProfile) (*PromptRouter, error) {
	hierarchy, err := newCategoryHierarchy(paths)
	if err != nil {
		return nil, err
	}
	return &PromptRouter{hierarchy: hierarchy, profile: profile}, nil
}

func (r *PromptRouter) Rewrite(parentPath []string, inputs []Input) (LevelRequest, error) {
	if r == nil || r.hierarchy == nil {
		return LevelRequest{}, errors.New("prompt router is not initialized")
	}
	candidates := r.hierarchy.Children(parentPath)
	if len(candidates) == 0 {
		return LevelRequest{}, errors.New("confirmed parent has no direct children")
	}
	request := LevelRequest{
		ParentPath:        append([]string(nil), parentPath...),
		CandidateChildren: candidates,
		HabitProfile:      r.profile,
	}
	request.SystemPrompt = BuildLevelSystemPrompt(request)
	request.UserPrompt = BuildLevelUserPrompt(inputs, request)
	return request, nil
}

func (r *PromptRouter) Hierarchy() *categoryHierarchy {
	return r.hierarchy
}
