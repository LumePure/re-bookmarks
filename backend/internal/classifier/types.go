package classifier

type Decision string

const (
	DecisionExistingFolder Decision = "existing_folder"
	DecisionNewFolder      Decision = "new_folder"
	DecisionDefer          Decision = "defer"
)

type Input struct {
	ID           string         `json:"id"`
	Title        string         `json:"title"`
	Domain       string         `json:"domain"`
	Path         string         `json:"path"`
	SanitizedURL string         `json:"sanitizedUrl"`
	Metadata     *InputMetadata `json:"metadata,omitempty"`
}

type InputMetadata struct {
	Available   bool   `json:"available"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Excerpt     string `json:"excerpt,omitempty"`
	SiteName    string `json:"ogSiteName,omitempty"`
	FinalURL    string `json:"finalUrl,omitempty"`
	HTTPStatus  int    `json:"httpStatus,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type AuditVerdict string

const (
	AuditSupported AuditVerdict = "supported"
	AuditUncertain AuditVerdict = "uncertain"
	AuditIncorrect AuditVerdict = "incorrect"
)

type AuditInput struct {
	Input     Input    `json:"evidence"`
	FinalPath []string `json:"finalPath"`
}

type AuditResult struct {
	ID            string       `json:"id"`
	Verdict       AuditVerdict `json:"verdict"`
	Confidence    float64      `json:"confidence"`
	Reason        string       `json:"reason"`
	SuggestedPath []string     `json:"suggestedPath,omitempty"`
}

type Result struct {
	ID           string   `json:"id"`
	Decision     Decision `json:"decision"`
	CategoryPath []string `json:"categoryPath"`
	Confidence   float64  `json:"confidence"`
	Reason       string   `json:"reason,omitempty"`
}

type LevelDecision string

const (
	LevelDecisionSelect LevelDecision = "select"
	LevelDecisionDefer  LevelDecision = "defer"
)

type LevelRequest struct {
	ParentPath        []string
	CandidateChildren []string
	HabitProfile      *HabitProfile
	SystemPrompt      string
	UserPrompt        string
}

type LevelResult struct {
	ID            string        `json:"id"`
	Decision      LevelDecision `json:"decision"`
	SelectedChild string        `json:"selectedChild"`
	Confidence    float64       `json:"confidence"`
	Reason        string        `json:"reason,omitempty"`
}

type Options struct {
	AllowNestedFolders     bool          `json:"allowNestedFolders"`
	MaxNestingLevel        int           `json:"maxNestingLevel"`
	MaxTopLevelFolders     int           `json:"maxTopLevelFolders"`
	MaxSubfoldersPerFolder int           `json:"maxSubfoldersPerFolder"`
	CustomPrompt           string        `json:"customPrompt,omitempty"`
	ExistingCategories     []string      `json:"existingCategories,omitempty"`
	ExistingFolderPaths    [][]string    `json:"existingFolderPaths,omitempty"`
	HabitProfile           *HabitProfile `json:"habitProfile,omitempty"`
}

type FolderRule struct {
	FolderPath []string `json:"folderPath"`
	Pattern    string   `json:"pattern"`
}

type HabitProfile struct {
	PromptHint               string         `json:"promptHint"`
	PreferredTopLevelFolders []string       `json:"preferredTopLevelFolders"`
	FolderRules              []FolderRule   `json:"folderRules"`
	AvoidRules               []string       `json:"avoidRules"`
	Learning                 *HabitLearning `json:"learning,omitempty"`
}

type HabitLearning struct {
	DepthVotes          VotePair             `json:"depthVotes"`
	StyleVotes          StyleVotePair        `json:"styleVotes"`
	CategoryCorrections []CategoryCorrection `json:"categoryCorrections"`
	DomainPreferences   []DomainPreference   `json:"domainPreferences"`
	RejectedFolderPaths []RejectedFolderPath `json:"rejectedFolderPaths"`
}

type VotePair struct {
	LevelOne int `json:"levelOne"`
	Nested   int `json:"nested"`
}

type StyleVotePair struct {
	Topic   int `json:"topic"`
	Purpose int `json:"purpose"`
}

type CategoryCorrection struct {
	FromFolderPath []string `json:"fromFolderPath"`
	ToFolderPath   []string `json:"toFolderPath"`
	Count          int      `json:"count"`
}

type DomainPreference struct {
	Domain     string   `json:"domain"`
	FolderPath []string `json:"folderPath"`
	Count      int      `json:"count"`
}

type RejectedFolderPath struct {
	FolderPath  []string `json:"folderPath"`
	Domain      string   `json:"domain,omitempty"`
	IsNewFolder bool     `json:"isNewFolder,omitempty"`
	Count       int      `json:"count"`
}
