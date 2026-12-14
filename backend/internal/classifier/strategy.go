package classifier

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	modelBatchSize = 10
)

type LevelClassifier interface {
	ClassifyLevel(ctx context.Context, inputs []Input, request LevelRequest) ([]LevelResult, error)
}

type Strategy struct {
	client LevelClassifier
}

type progressiveState struct {
	input      Input
	path       []string
	reasons    []string
	confidence float64
	done       bool
	deferred   bool
}

func NewStrategy(client LevelClassifier) *Strategy {
	return &Strategy{client: client}
}

func (s *Strategy) Classify(ctx context.Context, inputs []Input, options Options) ([]Result, error) {
	if s.client == nil {
		return nil, errors.New("level classifier is required")
	}
	if len(inputs) == 0 {
		return nil, nil
	}
	router, err := NewPromptRouter(options.ExistingFolderPaths, options.HabitProfile)
	if err != nil {
		return nil, err
	}
	hierarchy := router.Hierarchy()
	states := make([]*progressiveState, len(inputs))
	for index, input := range inputs {
		states[index] = &progressiveState{input: input, confidence: 1}
	}

	for {
		groups, order := groupActiveStates(states, hierarchy)
		if len(order) == 0 {
			break
		}
		for _, key := range order {
			group := groups[key]
			parent := append([]string(nil), group[0].path...)
			for _, batch := range chunkStates(group, modelBatchSize) {
				request, err := router.Rewrite(parent, stateInputs(batch))
				if err != nil {
					return buildFinalResults(states), err
				}
				if err := s.classifyLevelBatch(ctx, batch, request, hierarchy); err != nil {
					parentName := strings.Join(parent, " / ")
					if parentName == "" {
						parentName = "根目录"
					}
					return buildFinalResults(states), fmt.Errorf(
						"classify parent %q batch %s..%s (%d items): %w",
						parentName,
						batch[0].input.ID,
						batch[len(batch)-1].input.ID,
						len(batch),
						err,
					)
				}
			}
		}
	}
	return buildFinalResults(states), nil
}

func (s *Strategy) classifyLevelBatch(
	ctx context.Context,
	states []*progressiveState,
	request LevelRequest,
	hierarchy *categoryHierarchy,
) error {
	inputs := stateInputs(states)
	initial, err := s.client.ClassifyLevel(ctx, inputs, cloneLevelRequest(request))
	if err != nil {
		return err
	}
	initialByID := levelResultsByID(initial)

	for _, state := range states {
		result, exists := initialByID[state.input.ID]
		if !exists || !validLevelSelection(result, request.CandidateChildren) {
			deferState(state, "当前级没有有效分类结果")
			continue
		}
		if result.Decision == LevelDecisionDefer {
			deferState(state, result.Reason)
			continue
		}
		acceptLevel(state, result, hierarchy)
	}
	return nil
}

func groupActiveStates(states []*progressiveState, hierarchy *categoryHierarchy) (map[string][]*progressiveState, []string) {
	groups := make(map[string][]*progressiveState)
	var order []string
	for _, state := range states {
		if state.done {
			continue
		}
		if hierarchy.IsLeaf(state.path) {
			state.done = true
			continue
		}
		if len(hierarchy.Children(state.path)) == 0 {
			deferState(state, "当前路径没有可选子节点")
			continue
		}
		key := pathKey(state.path)
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		groups[key] = append(groups[key], state)
	}
	return groups, order
}

func acceptLevel(state *progressiveState, result LevelResult, hierarchy *categoryHierarchy) {
	state.path = append(state.path, result.SelectedChild)
	if result.Confidence < state.confidence {
		state.confidence = result.Confidence
	}
	if result.Reason != "" {
		state.reasons = append(state.reasons, fmt.Sprintf("%d级：%s", len(state.path), result.Reason))
	}
	if hierarchy.IsLeaf(state.path) {
		state.done = true
	}
}

func deferState(state *progressiveState, reason string) {
	state.done = true
	state.deferred = true
	state.path = nil
	if strings.TrimSpace(reason) != "" {
		state.reasons = append(state.reasons, reason)
	}
}

func validLevelSelection(result LevelResult, candidates []string) bool {
	if result.Decision == LevelDecisionDefer {
		return true
	}
	return result.Decision == LevelDecisionSelect &&
		result.Confidence > 0 && result.Confidence <= 1 &&
		containsString(candidates, result.SelectedChild)
}

func levelResultsByID(results []LevelResult) map[string]LevelResult {
	byID := make(map[string]LevelResult, len(results))
	for _, result := range results {
		byID[result.ID] = result
	}
	return byID
}

func stateInputs(states []*progressiveState) []Input {
	inputs := make([]Input, len(states))
	for index, state := range states {
		inputs[index] = state.input
	}
	return inputs
}

func chunkStates(states []*progressiveState, size int) [][]*progressiveState {
	var chunks [][]*progressiveState
	for start := 0; start < len(states); start += size {
		end := min(start+size, len(states))
		chunks = append(chunks, states[start:end])
	}
	return chunks
}

func cloneLevelRequest(request LevelRequest) LevelRequest {
	return LevelRequest{
		ParentPath:        append([]string(nil), request.ParentPath...),
		CandidateChildren: append([]string(nil), request.CandidateChildren...),
		HabitProfile:      request.HabitProfile,
		SystemPrompt:      request.SystemPrompt,
		UserPrompt:        request.UserPrompt,
	}
}

func buildFinalResults(states []*progressiveState) []Result {
	results := make([]Result, len(states))
	for index, state := range states {
		decision := DecisionExistingFolder
		if state.deferred {
			decision = DecisionDefer
		}
		results[index] = Result{
			ID:           state.input.ID,
			Decision:     decision,
			CategoryPath: append([]string(nil), state.path...),
			Confidence:   state.confidence,
			Reason:       strings.Join(state.reasons, "；"),
		}
	}
	return results
}
