package matching

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"jobpilot/backend/internal/discovery"
	"jobpilot/backend/internal/events"
)

const ScoringVersion = "v1.0"

type Profile struct {
	Candidate struct {
		TargetRoles []string `json:"target_roles"`
		Summary     string   `json:"summary"`
	} `json:"candidate"`
	Skills []struct {
		Name      string `json:"name"`
		Canonical string `json:"canonical_name"`
	} `json:"skills"`
	Education   []Period `json:"education"`
	Experiences []struct {
		Period
		Role         string   `json:"role"`
		Technologies []string `json:"technologies"`
	} `json:"experiences"`
	Projects []Project `json:"projects"`
}

type Period struct {
	Start   *string `json:"start_date"`
	End     *string `json:"end_date"`
	Current bool    `json:"is_current"`
}

type Project struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Summary      string   `json:"summary"`
	Technologies []string `json:"technologies"`
	Evidence     []struct {
		Claim    string `json:"claim_text"`
		Verified bool   `json:"verified"`
	} `json:"evidence"`
}

type Job struct {
	ID             string
	Status         string
	Title          string
	Company        string
	Location       string
	Remote         bool
	EmploymentType string
	Description    string
}

type Scores struct {
	IsEligible  bool        `json:"is_eligible"`
	Reasons     []string    `json:"eligibility_reasons"`
	Technical   float64     `json:"technical_score"`
	Role        float64     `json:"role_score"`
	Project     float64     `json:"project_score"`
	Preferred   float64     `json:"preferred_score"`
	Career      float64     `json:"career_score"`
	Total       float64     `json:"total_score"`
	Priority    string      `json:"priority_band"`
	Missing     []string    `json:"missing_skills"`
	Projects    []string    `json:"matching_project_ids"`
	Explanation Explanation `json:"explanation"`
}

type Explanation struct {
	MatchedMandatory      []string           `json:"matched_mandatory_skills"`
	MatchedPreferred      []string           `json:"matched_preferred_skills"`
	RoleCategory          string             `json:"role_category"`
	RoleSimilarity        float64            `json:"role_similarity"`
	BestProjectSimilarity float64            `json:"best_project_similarity"`
	ExperienceYears       float64            `json:"candidate_experience_years"`
	Threshold             float64            `json:"resume_threshold"`
	Qualifies             bool               `json:"qualifies_for_resume"`
	Weights               map[string]float64 `json:"weights"`
}

func Score(profile Profile, job Job, requirements events.Requirements, asOf time.Time, threshold float64) Scores {
	experience := experienceYears(profile, asOf)
	reasons := eligibility(profile, job, requirements, experience, asOf)
	skills := make(map[string]bool)
	for _, skill := range profile.Skills {
		skills[canonical(firstNonempty(skill.Canonical, skill.Name))] = true
	}
	roleText := append([]string{profile.Candidate.Summary}, profile.Candidate.TargetRoles...)
	for _, role := range profile.Experiences {
		roleText = append(roleText, role.Role)
		for _, skill := range role.Technologies {
			skills[canonical(skill)] = true
		}
	}
	for _, project := range profile.Projects {
		for _, skill := range project.Technologies {
			skills[canonical(skill)] = true
		}
	}
	technical, matchedMandatory, missing := coverage(requirements.MandatorySkills, skills)
	preferred, matchedPreferred, _ := coverage(requirements.PreferredSkills, skills)
	career := careerFit(profile.Candidate.TargetRoles, requirements.RoleCategory)
	roleSimilarity := cosine(embed(strings.Join(roleText, " ")), requirements.Embedding)
	role := 0.6*career + 40*roleSimilarity
	project, related, bestSimilarity := projectFit(profile.Projects, requirements)
	technical, role, project, preferred, career = round(technical), round(role), round(project), round(preferred), round(career)
	total := round(0.30*technical + 0.25*role + 0.20*project + 0.15*preferred + 0.10*career)
	return Scores{
		IsEligible: len(reasons) == 0, Reasons: reasons, Technical: technical, Role: role,
		Project: project, Preferred: preferred, Career: career, Total: total,
		Priority: priority(total), Missing: missing, Projects: related,
		Explanation: Explanation{
			MatchedMandatory: matchedMandatory, MatchedPreferred: matchedPreferred, RoleCategory: requirements.RoleCategory,
			RoleSimilarity: round(100 * roleSimilarity), BestProjectSimilarity: round(100 * bestSimilarity),
			ExperienceYears: round(experience), Threshold: threshold, Qualifies: len(reasons) == 0 && total >= threshold,
			Weights: map[string]float64{"technical": 0.30, "role": 0.25, "project": 0.20, "preferred": 0.15, "career": 0.10},
		},
	}
}

func eligibility(profile Profile, job Job, req events.Requirements, experience float64, asOf time.Time) []string {
	reasons := make([]string, 0, len(req.Blockers)+5)
	if job.Status != "analyzed" && job.Status != "active" && job.Status != "analyzing" {
		reasons = append(reasons, "job is closed or unavailable")
	}
	if req.Location != "india" && (req.Location != "global_remote" ||
		(!job.Remote && !strings.Contains(strings.ToLower(job.Title+" "+job.Location+" "+job.Description), "remote"))) {
		reasons = append(reasons, "posting does not establish India or global remote eligibility")
	}
	kind := req.EmploymentKind
	if kind == "unknown" {
		kind = job.EmploymentType
	}
	switch {
	case job.EmploymentType == "contract" || job.EmploymentType == "part_time":
		reasons = append(reasons, "posting lists contract or part-time work")
	case kind == "internship" && !req.Internship:
		reasons = append(reasons, "posting does not accept internship candidates")
	case kind == "full_time" && !req.Fresher:
		reasons = append(reasons, "full-time posting does not accept freshers")
	case kind != "internship" && kind != "full_time":
		reasons = append(reasons, "posting does not establish an internship or full-time role")
	}
	if req.StudentOnly && !enrolled(profile.Education, asOf) {
		reasons = append(reasons, "posting requires current enrollment")
	}
	if req.MinYears != nil && (*req.MinYears > 1 || experience+0.00001 < *req.MinYears) {
		reasons = append(reasons, "minimum experience exceeds candidate or fresher limits")
	}
	if req.MaxYears != nil && experience-0.00001 > *req.MaxYears {
		reasons = append(reasons, "candidate exceeds the advertised experience range")
	}
	if req.RoleCategory == "other" {
		reasons = append(reasons, "role is outside the target categories")
	}
	for _, blocker := range req.Blockers {
		reasons = append(reasons, blocker)
	}
	return reasons
}

func enrolled(education []Period, asOf time.Time) bool {
	for _, study := range education {
		start, end := parseDate(study.Start), parseDate(study.End)
		if !end.IsZero() && !end.Before(asOf.Truncate(24*time.Hour)) && (start.IsZero() || !start.After(asOf)) {
			return true
		}
	}
	return false
}

func experienceYears(profile Profile, asOf time.Time) float64 {
	type interval struct{ start, end time.Time }
	var intervals []interval
	for _, job := range profile.Experiences {
		start, end := parseDate(job.Start), parseDate(job.End)
		if (end.IsZero() && job.Current) || end.After(asOf) {
			end = asOf
		}
		if !start.IsZero() && end.After(start) {
			intervals = append(intervals, interval{start, end})
		}
	}
	if len(intervals) == 0 {
		return 0
	}
	slices.SortFunc(intervals, func(a, b interval) int { return a.start.Compare(b.start) })
	start, end := intervals[0].start, intervals[0].end
	var days float64
	for _, next := range intervals[1:] {
		if next.start.After(end) {
			days += end.Sub(start).Hours() / 24
			start, end = next.start, next.end
		} else if next.end.After(end) {
			end = next.end
		}
	}
	days += end.Sub(start).Hours() / 24
	return days / 365.25
}

func parseDate(value *string) time.Time {
	if value == nil {
		return time.Time{}
	}
	date, _ := time.Parse(time.DateOnly, *value)
	return date
}

func careerFit(targets []string, category string) float64 {
	if category == "other" || category == "" {
		return 0
	}
	for _, role := range targets {
		if discovery.RoleCategory(role) == category || canonical(role) == category {
			return 100
		}
	}
	if len(targets) == 0 {
		return 60
	}
	return 0
}

func coverage(required []string, known map[string]bool) (float64, []string, []string) {
	matched, missing := make([]string, 0), make([]string, 0)
	seen := make(map[string]bool)
	for _, raw := range required {
		skill := canonical(raw)
		if skill == "" || seen[skill] {
			continue
		}
		seen[skill] = true
		if known[skill] {
			matched = append(matched, skill)
		} else {
			missing = append(missing, skill)
		}
	}
	if len(seen) == 0 {
		return 100, matched, missing
	}
	return 100 * float64(len(matched)) / float64(len(seen)), matched, missing
}

func projectFit(projects []Project, req events.Requirements) (float64, []string, float64) {
	type hit struct {
		id    string
		score float64
	}
	hits := make([]hit, 0, len(projects))
	best, bestSimilarity := 0.0, 0.0
	for _, project := range projects {
		text := append([]string{project.Title, project.Summary}, project.Technologies...)
		technical := make(map[string]bool, len(project.Technologies))
		for _, tech := range project.Technologies {
			technical[canonical(tech)] = true
		}
		for _, evidence := range project.Evidence {
			if evidence.Verified {
				text = append(text, evidence.Claim)
			}
		}
		similarity := cosine(embed(strings.Join(text, " ")), req.Embedding)
		keywords := append(slices.Clone(req.MandatorySkills), req.PreferredSkills...)
		keywordScore := 100 * similarity
		if len(keywords) > 0 {
			keywordScore, _, _ = coverage(keywords, technical)
		}
		score := .6*keywordScore + 40*similarity
		if score >= 20 && project.ID != "" {
			hits = append(hits, hit{project.ID, score})
		}
		best = max(best, score)
		bestSimilarity = max(bestSimilarity, similarity)
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return strings.Compare(a.id, b.id)
	})
	ids := make([]string, 0, min(3, len(hits)))
	for _, item := range hits[:min(3, len(hits))] {
		ids = append(ids, item.id)
	}
	return best, ids, bestSimilarity
}

var aliases = map[string]string{
	"golang": "go", "postgres": "postgresql", "k8s": "kubernetes", "ts": "typescript", "reactjs": "react",
	"js": "javascript", "nodejs": "node", "apis": "api", "microservices": "microservice",
	"node.js": "node", "react.js": "react",
}
var wordPattern = regexp.MustCompile(`[a-z0-9][a-z0-9+#]*`)

func canonical(value string) string {
	value = strings.ToLower(strings.Join(strings.Fields(value), " "))
	return firstNonempty(aliases[value], value)
}

func firstNonempty(first, second string) string {
	if first != "" {
		return first
	}
	return second
}

func embed(text string) []float64 {
	values := make([]float64, events.EmbeddingDimensions)
	for _, word := range wordPattern.FindAllString(strings.ToLower(text), -1) {
		checksum := sha256.Sum256([]byte(canonical(word)))
		index := binary.BigEndian.Uint16(checksum[:2]) % events.EmbeddingDimensions
		values[index]++
	}
	return values
}

func cosine(a, b []float64) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, aa, bb float64
	for i, value := range a {
		dot += value * b[i]
		aa += value * value
		bb += b[i] * b[i]
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return min(1, dot/math.Sqrt(aa*bb))
}

func priority(score float64) string {
	switch {
	case score >= 85:
		return "excellent"
	case score >= 70:
		return "strong"
	case score >= 55:
		return "moderate"
	default:
		return "low"
	}
}

func round(value float64) float64 { return math.Round(value*100) / 100 }
