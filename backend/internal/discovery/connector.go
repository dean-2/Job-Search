package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Connector interface {
	Poll(context.Context, Source) ([]Posting, error)
}

type ProviderURLs struct {
	Greenhouse string
	Lever      string
	Ashby      string
}

type boardConnector struct {
	kind    string
	base    string
	fetcher fetcher
}

func Connectors(client *http.Client, urls ProviderURLs) (map[string]Connector, error) {
	connectors := make(map[string]Connector, 4)
	fetch := fetcher{client}
	for kind, base := range map[string]string{Greenhouse: urls.Greenhouse, Lever: urls.Lever, Ashby: urls.Ashby} {
		endpoint, err := publicURL(base)
		if err != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return nil, ErrInvalidSource
		}
		connectors[kind] = boardConnector{kind: kind, base: base, fetcher: fetch}
	}
	connectors[Career] = careerFeed{fetcher: fetch}
	return connectors, nil
}

func (connector boardConnector) Poll(ctx context.Context, source Source) ([]Posting, error) {
	if !slugFormat.MatchString(source.Slug) {
		return nil, ErrInvalidSource
	}
	segments := []string{source.Slug}
	query := url.Values{}
	if connector.kind == Greenhouse {
		segments = append(segments, "jobs")
		query.Set("content", "true")
	}
	if connector.kind == Lever {
		query.Set("mode", "json")
	}
	endpoint, err := url.JoinPath(connector.base, segments...)
	if err != nil {
		return nil, ErrInvalidSource
	}
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	body, err := connector.fetcher.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	switch connector.kind {
	case Greenhouse:
		return greenhousePostings(body, source.Name)
	case Lever:
		return leverPostings(body, source.Name)
	default:
		return ashbyPostings(body, source.Name)
	}
}

func greenhousePostings(data []byte, company string) ([]Posting, error) {
	var response struct {
		Jobs []struct {
			ID          int64  `json:"id"`
			Title       string `json:"title"`
			Content     string `json:"content"`
			AbsoluteURL string `json:"absolute_url"`
			Location    struct {
				Name string `json:"name"`
			} `json:"location"`
		} `json:"jobs"`
		Meta struct {
			Total *int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(data, &response); err != nil || response.Jobs == nil ||
		(response.Meta.Total != nil && *response.Meta.Total != len(response.Jobs)) {
		return nil, errors.New("invalid or incomplete Greenhouse job feed")
	}
	result := make([]Posting, 0, len(response.Jobs))
	for _, job := range response.Jobs {
		result = append(result, Posting{
			ExternalID: strconv.FormatInt(job.ID, 10), Title: job.Title, Company: company,
			Description: job.Content, URL: job.AbsoluteURL, Location: job.Location.Name,
		})
	}
	return result, nil
}

func leverPostings(data []byte, company string) ([]Posting, error) {
	var response []struct {
		ID               string `json:"id"`
		Text             string `json:"text"`
		Description      string `json:"description"`
		DescriptionPlain string `json:"descriptionPlain"`
		AdditionalPlain  string `json:"additionalPlain"`
		HostedURL        string `json:"hostedUrl"`
		WorkplaceType    string `json:"workplaceType"`
		CreatedAt        int64  `json:"createdAt"`
		Lists            []struct {
			Text    string `json:"text"`
			Content string `json:"content"`
		} `json:"lists"`
		Categories struct {
			Location     string   `json:"location"`
			AllLocations []string `json:"allLocations"`
			Commitment   string   `json:"commitment"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(data, &response); err != nil || response == nil {
		return nil, errors.New("invalid Lever job feed")
	}
	result := make([]Posting, 0, len(response))
	for _, job := range response {
		description := job.Description
		if description == "" {
			description = job.DescriptionPlain
		}
		for _, list := range job.Lists {
			description += "\n" + list.Text + "\n" + list.Content
		}
		location := job.Categories.Location
		if len(job.Categories.AllLocations) > 0 {
			location = strings.Join(job.Categories.AllLocations, ", ")
		}
		var posted *time.Time
		if job.CreatedAt > 0 {
			value := time.UnixMilli(job.CreatedAt).UTC()
			posted = &value
		}
		result = append(result, Posting{
			ExternalID: job.ID, Title: job.Text, Company: company, Description: description + "\n" + job.AdditionalPlain,
			URL: job.HostedURL, Location: location, EmploymentType: job.Categories.Commitment,
			Remote: strings.EqualFold(job.WorkplaceType, "remote"), PostedAt: posted,
		})
	}
	return result, nil
}

func ashbyPostings(data []byte, company string) ([]Posting, error) {
	var response struct {
		Jobs []struct {
			Title            string     `json:"title"`
			Location         string     `json:"location"`
			EmploymentType   string     `json:"employmentType"`
			DescriptionHTML  string     `json:"descriptionHtml"`
			DescriptionPlain string     `json:"descriptionPlain"`
			JobURL           string     `json:"jobUrl"`
			IsRemote         bool       `json:"isRemote"`
			IsListed         *bool      `json:"isListed"`
			WorkplaceType    string     `json:"workplaceType"`
			PublishedAt      *time.Time `json:"publishedAt"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(data, &response); err != nil || response.Jobs == nil {
		return nil, errors.New("invalid Ashby job feed")
	}
	result := make([]Posting, 0, len(response.Jobs))
	for _, job := range response.Jobs {
		if job.IsListed != nil && !*job.IsListed {
			continue
		}
		id := ""
		if endpoint, err := url.Parse(job.JobURL); err == nil {
			parts := strings.Split(strings.Trim(endpoint.Path, "/"), "/")
			id = parts[len(parts)-1]
		}
		description := job.DescriptionHTML
		if description == "" {
			description = job.DescriptionPlain
		}
		result = append(result, Posting{
			ExternalID: id, Title: job.Title, Company: company, Location: job.Location, URL: job.JobURL,
			EmploymentType: job.EmploymentType, Description: description, PostedAt: job.PublishedAt,
			Remote: job.IsRemote || strings.EqualFold(job.WorkplaceType, "remote"),
		})
	}
	return result, nil
}
