package matching

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"jobpilot/backend/internal/events"
)

func TestScoringAndHardEligibility(t *testing.T) {
	const projectID = "906a2079-ff7d-4a90-abf6-a194a4bb61af"
	var profile Profile
	if err := json.Unmarshal([]byte(`{
  "candidate":{"target_roles":["Backend Development"],"summary":"Go API PostgreSQL"},
  "skills":[{"name":"Golang","canonical_name":"golang"},{"name":"Postgres"}],
  "education":[{"start_date":"2024-09-01","end_date":"2027-08-01"}],
  "projects":[{"id":"`+projectID+`","title":"Go API","summary":"PostgreSQL","technologies":["Go","PostgreSQL"],
               "evidence":[{"claim_text":"Go API PostgreSQL","verified":true}]}]
 }`), &profile); err != nil {
		t.Fatal(err)
	}
	job := Job{Status: "analyzed", Title: "Backend Intern", Location: "Bengaluru, India", EmploymentType: "internship"}
	req := events.Requirements{
		MandatorySkills: []string{"go", "postgresql"}, PreferredSkills: []string{"go"}, Internship: true, StudentOnly: true,
		Location: "india", EmploymentKind: "internship", RoleCategory: "backend", Embedding: embed("Go API PostgreSQL backend"),
	}
	asOf := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	qualified := Score(profile, job, req, asOf, 70)
	if !qualified.IsEligible || !qualified.Explanation.Qualifies || qualified.Technical != 100 ||
		qualified.Total < 85 || len(qualified.Projects) != 1 || qualified.Projects[0] != projectID {
		t.Fatalf("valid verified profile did not qualify: %+v", qualified)
	}
	want := round(.30*qualified.Technical + .25*qualified.Role + .20*qualified.Project + .15*qualified.Preferred + .10*qualified.Career)
	if want != qualified.Total {
		t.Fatalf("wrong score %.2f: want %.2f", qualified.Total, want)
	}
	req.Location = "ineligible"
	blocked := Score(profile, job, req, asOf, 70)
	if blocked.IsEligible || blocked.Explanation.Qualifies || blocked.Total != qualified.Total || len(blocked.Reasons) == 0 {
		t.Fatalf("hard eligibility failed to override high relevance: %+v", blocked)
	}
	req.Location = "india"
	req.MandatorySkills = append(req.MandatorySkills, "k8s", "kubernetes")
	missing := Score(profile, job, req, asOf, 70)
	if strings.Join(missing.Missing, ",") != "kubernetes" || missing.Technical != 66.67 {
		t.Fatalf("unrecognized aliased skills: %+v", missing)
	}
}
