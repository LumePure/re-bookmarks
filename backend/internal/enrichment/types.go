package enrichment

type Input struct {
	ID                  string   `json:"id"`
	OriginalTitle       string   `json:"originalTitle"`
	URL                 string   `json:"url"`
	CategoryPath        []string `json:"categoryPath"`
	EvidenceTitle       string   `json:"evidenceTitle,omitempty"`
	EvidenceDescription string   `json:"evidenceDescription,omitempty"`
	SearchDescription   string   `json:"searchDescription,omitempty"`
	EvidenceContent     string   `json:"evidenceContent,omitempty"`
}

type Description struct {
	Function string   `json:"function"`
	Scenario string   `json:"scenario"`
	Platform []string `json:"platform"`
	Notes    string   `json:"notes,omitempty"`
}

type Draft struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	VisibleTags     []string    `json:"visibleTags"`
	Summary         string      `json:"summary"`
	Description     Description `json:"description"`
	Tags            []string    `json:"tags"`
	EvidenceSummary string      `json:"evidenceSummary"`
}

type Result struct {
	Draft
	BookmarkTitle string `json:"bookmarkTitle"`
}
