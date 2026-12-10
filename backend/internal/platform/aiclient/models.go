package aiclient

type Candidate struct {
	FullName    string   `json:"full_name" max:"200"`
	Email       string   `json:"email" max:"254"`
	Phone       string   `json:"phone" max:"64"`
	Location    string   `json:"location" max:"200"`
	Links       []string `json:"links" max:"25" itemmax:"2048"`
	Summary     string   `json:"summary" max:"5000"`
	TargetRoles []string `json:"target_roles" max:"25" itemmax:"120"`
}

type Education struct {
	Institution  string   `json:"institution" max:"250"`
	Degree       string   `json:"degree" max:"200"`
	FieldOfStudy string   `json:"field_of_study" max:"200"`
	StartDate    *Date    `json:"start_date"`
	EndDate      *Date    `json:"end_date"`
	GPA          string   `json:"gpa" max:"50"`
	Highlights   []string `json:"highlights" max:"30" itemmax:"1500"`
}

type Skill struct {
	Name        string `json:"name" max:"120"`
	Category    string `json:"category" max:"120"`
	Proficiency string `json:"proficiency" max:"120"`
}

type Experience struct {
	Organization   string   `json:"organization" max:"250"`
	Role           string   `json:"role" max:"200"`
	Location       string   `json:"location" max:"200"`
	EmploymentType string   `json:"employment_type" max:"100"`
	StartDate      *Date    `json:"start_date"`
	EndDate        *Date    `json:"end_date"`
	IsCurrent      bool     `json:"is_current"`
	Highlights     []string `json:"highlights" max:"30" itemmax:"1500"`
	Technologies   []string `json:"technologies" max:"50" itemmax:"120"`
}

type Evidence struct {
	ClaimText    string `json:"claim_text" max:"1500"`
	MetricValue  string `json:"metric_value" max:"120"`
	EvidenceType string `json:"evidence_type" max:"120"`
}

type Project struct {
	Title        string     `json:"title" max:"250"`
	Tagline      string     `json:"tagline" max:"500"`
	RepoURL      string     `json:"repo_url" max:"2048"`
	LiveURL      string     `json:"live_url" max:"2048"`
	StartDate    *Date      `json:"start_date"`
	EndDate      *Date      `json:"end_date"`
	Technologies []string   `json:"technologies" max:"50" itemmax:"120"`
	Summary      string     `json:"summary" max:"5000"`
	Evidence     []Evidence `json:"evidence" max:"30"`
}

type Achievement struct {
	Title       string `json:"title" max:"250"`
	Issuer      string `json:"issuer" max:"200"`
	AchievedAt  *Date  `json:"achieved_at"`
	Description string `json:"description" max:"1500"`
	ProofURL    string `json:"proof_url" max:"2048"`
}

type ParseRequest struct {
	MediaType     string `json:"media_type"`
	ContentBase64 []byte `json:"content_base64" max:"6990508"`
}

type ParseResponse struct {
	Candidate    Candidate     `json:"candidate"`
	Education    []Education   `json:"education" max:"100"`
	Skills       []Skill       `json:"skills" max:"100"`
	Experiences  []Experience  `json:"experiences" max:"100"`
	Projects     []Project     `json:"projects" max:"100"`
	Achievements []Achievement `json:"achievements" max:"100"`
}

// Date carries an ISO 8601 calendar date on the wire.
type Date string
