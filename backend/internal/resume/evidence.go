package resume

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"jobpilot/backend/internal/events"
)

type snapshot struct {
	Candidate struct {
		ID, FullName, Email, Phone, Location, Summary string
		Links                                         []string
	}
	Skills    []struct{ ID, Name string }
	Education []struct {
		ID, Institution, Degree string
		Highlights              []string
	}
	Experiences []struct {
		ID, Organization, Role string
		Highlights             []string
	}
	Projects []struct {
		ID, Title, Summary string
		Evidence           []struct {
			ID       string
			Claim    string `json:"claim_text"`
			Verified bool
		}
	}
	Achievements []struct{ ID, Title, Description string }
}

func (profile *snapshot) decode(raw json.RawMessage) error {
	var contact struct {
		Candidate struct {
			FullName string `json:"full_name"`
		} `json:"candidate"`
	}
	if err := json.Unmarshal(raw, profile); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &contact); err != nil {
		return err
	}
	profile.Candidate.FullName = contact.Candidate.FullName
	return nil
}

func evidence(raw json.RawMessage) ([]events.Claim, string, error) {
	var profile snapshot
	if err := profile.decode(raw); err != nil {
		return nil, "", err
	}
	result := make([]events.Claim, 0)
	seen := make(map[events.Claim]bool)
	add := func(section, kind, id, text string) {
		text = clean(text)
		if id == "" || text == "" || utf8.RuneCountInString(text) > 5000 || len(result) >= 300 {
			return
		}
		claim := events.Claim{Section: section, SourceType: kind, SourceID: id, Text: text}
		if !seen[claim] {
			result = append(result, claim)
			seen[claim] = true
		}
	}
	c := profile.Candidate
	for _, value := range append([]string{c.FullName, c.Email, c.Phone, c.Location}, c.Links...) {
		add("contact", "candidate", c.ID, value)
	}
	add("summary", "candidate", c.ID, c.Summary)
	for _, item := range profile.Skills {
		add("skills", "skill", item.ID, item.Name)
	}
	for _, item := range profile.Experiences {
		add("experience", "experience", item.ID, joinPair(item.Role, " at ", item.Organization))
		for _, text := range item.Highlights {
			add("experience", "experience", item.ID, text)
		}
	}
	for _, item := range profile.Education {
		add("education", "education", item.ID, joinPair(item.Degree, ", ", item.Institution))
		for _, text := range item.Highlights {
			add("education", "education", item.ID, text)
		}
	}
	for _, item := range profile.Projects {
		add("projects", "project", item.ID, item.Title)
		add("projects", "project", item.ID, item.Summary)
		for _, fact := range item.Evidence {
			if fact.Verified {
				add("projects", "project_evidence", fact.ID, fact.Claim)
			}
		}
	}
	for _, item := range profile.Achievements {
		add("achievements", "achievement", item.ID, item.Title)
		add("achievements", "achievement", item.ID, item.Description)
	}
	name := strings.TrimSpace(c.FullName)
	if name == "" || len(result) == 0 {
		return nil, "", errors.New("verified profile has no usable contact evidence")
	}
	return result, name, nil
}

func joinPair(left, join, right string) string {
	if strings.TrimSpace(left) == "" {
		return right
	}
	if strings.TrimSpace(right) == "" {
		return left
	}
	return left + join + right
}

func clean(value string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(value, "\x00", "")), " ")
}

func verifyClaims(allowed, selected []events.Claim) bool {
	possible := make(map[events.Claim]bool, len(allowed))
	for _, claim := range allowed {
		possible[claim] = true
	}
	for _, claim := range selected {
		if !possible[claim] {
			return false
		}
		delete(possible, claim)
	}
	for claim := range possible {
		if claim.Section == "contact" {
			return false
		}
	}
	return true
}

func verifyLetter(text, name, role, organization string, requested bool, selected []events.Claim) bool {
	if !requested {
		return text == ""
	}
	header := "Dear Hiring Team,\n\nI am applying for the " + role + " role at " + organization + ".\n\nHere are a few relevant details from my background:\n"
	footer := "\n\nThank you for considering my application.\n\n" + name + "\n"
	if !strings.HasPrefix(text, header) || !strings.HasSuffix(text, footer) {
		return false
	}
	bullets := strings.Split(strings.TrimSuffix(strings.TrimPrefix(text, header), footer), "\n")
	if len(bullets) == 0 || len(bullets) > 3 {
		return false
	}
	allowed := make(map[string]bool, len(selected))
	for _, claim := range selected {
		if claim.Section != "contact" {
			allowed["- "+claim.Text] = true
		}
	}
	for _, bullet := range bullets {
		if !allowed[bullet] {
			return false
		}
		delete(allowed, bullet)
	}
	return true
}
