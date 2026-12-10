package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type careerFeed struct {
	fetcher fetcher
}

func (feed careerFeed) Poll(ctx context.Context, source Source) ([]Posting, error) {
	body, err := feed.fetcher.get(ctx, source.URL)
	if err != nil {
		return nil, err
	}
	type entry struct {
		ID          string `xml:"id"`
		GUID        string `xml:"guid"`
		Title       string `xml:"title"`
		Description string `xml:"description"`
		Summary     string `xml:"summary"`
		Content     string `xml:"content"`
		PubDate     string `xml:"pubDate"`
		Published   string `xml:"published"`
		Links       []struct {
			Rel  string `xml:"rel,attr"`
			Href string `xml:"href,attr"`
			Text string `xml:",chardata"`
		} `xml:"link"`
	}
	var document struct {
		XMLName xml.Name
		Channel *struct {
			Items []entry `xml:"item"`
		} `xml:"channel"`
		Entries []entry `xml:"entry"`
	}
	if err := xml.Unmarshal(body, &document); err != nil {
		return nil, errors.New("invalid career feed")
	}
	entries := document.Entries
	switch {
	case document.XMLName.Local == "rss" && document.Channel != nil:
		entries = document.Channel.Items
	case document.XMLName.Local == "feed":
	default:
		return nil, errors.New("career source is not an RSS or Atom feed")
	}
	origin, err := publicURL(source.URL)
	if err != nil {
		return nil, err
	}
	result := make([]Posting, 0, len(entries))
	for _, item := range entries {
		link := ""
		for _, candidate := range item.Links {
			if candidate.Rel != "" && candidate.Rel != "alternate" {
				continue
			}
			if resolved, err := origin.Parse(first(candidate.Href, candidate.Text)); err == nil {
				link = resolved.String()
				break
			}
		}
		result = append(result, Posting{
			ExternalID: first(item.ID, item.GUID, link), Title: item.Title, Company: source.Name,
			Description: first(item.Content, item.Description, item.Summary), URL: link,
			PostedAt: postingDate(first(item.Published, item.PubDate)),
		})
	}
	return result, nil
}

func (feed careerFeed) readPosting(ctx context.Context, source Source, link *url.URL) (Posting, error) {
	body, err := feed.fetcher.get(ctx, link.String())
	if err != nil {
		return Posting{}, err
	}
	tokenizer := html.NewTokenizer(bytes.NewReader(body))
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			return Posting{}, ErrPostingNotFound
		case html.StartTagToken:
			tag := tokenizer.Token()
			if tag.Data != "script" || attribute(tag, "type") != "application/ld+json" {
				continue
			}
			if tokenizer.Next() != html.TextToken {
				continue
			}
			var structured any
			if json.Unmarshal(tokenizer.Text(), &structured) != nil {
				continue
			}
			if posting, found := jobJSONLD(structured, 0); found {
				return Posting{
					ExternalID: link.String(), Title: posting.Title, Description: posting.Description,
					Company: first(posting.HiringOrganization.Name, source.Name), URL: link.String(),
					Location: strings.Join(posting.JobLocation.elements(), ", "), PostedAt: postingDate(posting.DatePosted),
					EmploymentType: strings.Join(posting.EmploymentType, ", "),
					Remote:         strings.EqualFold(posting.JobLocationType, "TELECOMMUTE"),
				}, nil
			}
		}
	}
}

type stringsValue []string

func (values *stringsValue) UnmarshalJSON(data []byte) error {
	var single string
	if json.Unmarshal(data, &single) == nil {
		*values = []string{single}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(values))
}

type jobLocation struct {
	Address struct {
		Locality string          `json:"addressLocality"`
		Region   string          `json:"addressRegion"`
		Country  json.RawMessage `json:"addressCountry"`
	} `json:"address"`
}

type locations []jobLocation

func (list *locations) UnmarshalJSON(data []byte) error {
	var single jobLocation
	if json.Unmarshal(data, &single) == nil {
		*list = []jobLocation{single}
		return nil
	}
	return json.Unmarshal(data, (*[]jobLocation)(list))
}

func (list locations) elements() []string {
	var result []string
	for _, item := range list {
		var country string
		if json.Unmarshal(item.Address.Country, &country) != nil {
			var record struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(item.Address.Country, &record)
			country = record.Name
		}
		for _, value := range []string{item.Address.Locality, item.Address.Region, country} {
			if value != "" {
				result = append(result, value)
			}
		}
	}
	return result
}

type jobStructured struct {
	Title              string       `json:"title"`
	Description        string       `json:"description"`
	DatePosted         string       `json:"datePosted"`
	EmploymentType     stringsValue `json:"employmentType"`
	JobLocation        locations    `json:"jobLocation"`
	JobLocationType    string       `json:"jobLocationType"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
}

func jobJSONLD(value any, depth int) (jobStructured, bool) {
	if depth > 8 {
		return jobStructured{}, false
	}
	switch data := value.(type) {
	case []any:
		for _, element := range data {
			if job, ok := jobJSONLD(element, depth+1); ok {
				return job, true
			}
		}
	case map[string]any:
		kind := data["@type"]
		found := kind == "JobPosting"
		if kinds, ok := kind.([]any); ok {
			for _, entry := range kinds {
				found = found || entry == "JobPosting"
			}
		}
		if found {
			raw, err := json.Marshal(data)
			if err == nil {
				var posting jobStructured
				if json.Unmarshal(raw, &posting) == nil && posting.Title != "" && posting.Description != "" {
					return posting, true
				}
			}
		}
		if graph, ok := data["@graph"]; ok {
			return jobJSONLD(graph, depth+1)
		}
	}
	return jobStructured{}, false
}

func attribute(token html.Token, name string) string {
	for _, item := range token.Attr {
		if item.Key == name {
			return strings.ToLower(strings.TrimSpace(item.Val))
		}
	}
	return ""
}

func first(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func postingDate(value string) *time.Time {
	for _, layout := range []string{time.RFC3339, time.DateOnly, time.RFC1123Z, time.RFC1123, time.RFC822Z} {
		if date, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			utc := date.UTC()
			return &utc
		}
	}
	return nil
}
