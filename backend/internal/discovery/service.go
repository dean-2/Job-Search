package discovery

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

//go:embed registry.json
var seedRegistry []byte

var (
	ErrRateLimited = errors.New("job source request is rate limited")
	ErrConnector   = errors.New("could not collect postings from the job source")
)

type Service struct {
	repo       *Repository
	connectors map[string]Connector
	career     careerFeed
	rate       *limiter
	log        *slog.Logger
}

func NewService(repo *Repository, client *http.Client, urls ProviderURLs, log *slog.Logger) (*Service, error) {
	connectors, err := Connectors(client, urls)
	if err != nil {
		return nil, err
	}
	return &Service{
		repo: repo, connectors: connectors, career: careerFeed{fetcher{client}},
		rate: &limiter{next: make(map[string]time.Time)}, log: log,
	}, nil
}

func (service *Service) Seed(ctx context.Context, enabled bool) error {
	var items []SourceInput
	if err := json.Unmarshal(seedRegistry, &items); err != nil {
		return err
	}
	return service.repo.seed(ctx, items, enabled)
}

func (service *Service) Sources(ctx context.Context) ([]Source, error) {
	return service.repo.sources(ctx, false)
}

func (service *Service) SaveSource(ctx context.Context, input SourceInput) (Source, error) {
	if err := input.validate(); err != nil {
		return Source{}, err
	}
	return service.repo.saveSource(ctx, input)
}

func (service *Service) Schedule(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		sources, err := service.repo.sources(ctx, true)
		if err != nil && ctx.Err() == nil {
			service.log.Error("enumerate job sources", "error", err)
		}
		for _, source := range sources {
			if source.LastPolledAt != nil && time.Since(*source.LastPolledAt) < interval {
				continue
			}
			if _, err := service.poll(ctx, source); err != nil && ctx.Err() == nil && !errors.Is(err, ErrRateLimited) {
				service.log.Warn("scheduled source poll failed", "source_id", source.ID, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (service *Service) Poll(ctx context.Context, id string) (PollResult, error) {
	source, err := service.repo.source(ctx, id)
	if err != nil {
		return PollResult{}, err
	}
	return service.poll(ctx, source)
}

func (service *Service) poll(ctx context.Context, source Source) (PollResult, error) {
	var result PollResult
	connector, exists := service.connectors[source.Type]
	if !exists || !source.Enabled {
		return result, ErrDisabled
	}
	if err := service.rate.wait(ctx, source.Type+":"+source.Slug, source.MaxRPM); err != nil {
		return result, err
	}
	runID, started, err := service.repo.beginPoll(ctx, source.ID)
	if err != nil {
		return result, err
	}
	fetched, err := connector.Poll(ctx, source)
	if err != nil || len(fetched) > 2000 {
		failure := ErrConnector
		if err != nil {
			failure = fmt.Errorf("%w: %v", ErrConnector, err)
		}
		return result, service.persistPollError(ctx, runID, failure)
	}
	postings := make([]normalized, 0, len(fetched))
	seen := make(map[string]bool, len(fetched))
	complete := true
	for _, posting := range fetched {
		job, ok := cleanPosting(posting)
		if !ok {
			complete = false
			continue
		}
		if seen[job.ExternalID] {
			continue
		}
		seen[job.ExternalID] = true
		postings = append(postings, job)
	}
	slices.SortStableFunc(postings, func(a, b normalized) int {
		return strings.Compare(a.CanonicalHash, b.CanonicalHash)
	})
	result, err = service.repo.finishPoll(ctx, source, runID, started, postings, complete, len(fetched))
	if err != nil {
		return result, service.persistPollError(ctx, runID, err)
	}
	return result, nil
}

func (service *Service) persistPollError(ctx context.Context, runID string, failure error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	reason := "job poll could not be committed"
	if errors.Is(failure, ErrConnector) {
		reason = failure.Error()
	}
	return errors.Join(failure, service.repo.failPoll(cleanup, runID, reason))
}

func (service *Service) ListJobs(ctx context.Context) (json.RawMessage, error) {
	return service.repo.listJobs(ctx)
}

func (service *Service) AddURL(ctx context.Context, value string) (ManualResult, error) {
	var result ManualResult
	canonical, err := canonicalLink(value)
	if err != nil {
		return result, err
	}
	link, err := url.Parse(canonical)
	if err != nil {
		return result, ErrInvalidURL
	}
	posting, err := service.lookupURL(ctx, link)
	if err != nil {
		return result, err
	}
	posting.ExternalID = canonical
	job, ok := cleanPosting(posting)
	if !ok {
		return result, ErrPostingNotFound
	}
	return service.repo.saveManual(ctx, job)
}

func (service *Service) lookupURL(ctx context.Context, link *url.URL) (Posting, error) {
	sources, err := service.repo.sources(ctx, true)
	if err != nil {
		return Posting{}, err
	}
	kind, slug := boardPath(link)
	if kind != "" {
		source := Source{Name: strings.ReplaceAll(slug, "-", " "), Type: kind, Slug: slug, MaxRPM: 6}
		for _, configured := range sources {
			if configured.Type == kind && configured.Slug == slug {
				source = configured
				break
			}
		}
		if err := service.rate.wait(ctx, kind+":"+slug, source.MaxRPM); err != nil {
			return Posting{}, err
		}
		postings, err := service.connectors[kind].Poll(ctx, source)
		if err != nil {
			return Posting{}, ErrConnector
		}
		for _, item := range postings {
			if samePostingURL(item.URL, link.String()) {
				return item, nil
			}
		}
		return Posting{}, ErrPostingNotFound
	}
	for _, source := range sources {
		if source.Type != Career {
			continue
		}
		origin, err := url.Parse(source.URL)
		if err == nil && origin.Hostname() == link.Hostname() {
			if err := service.rate.wait(ctx, source.Type+":"+source.Slug, source.MaxRPM); err != nil {
				return Posting{}, err
			}
			return service.career.readPosting(ctx, source, link)
		}
	}
	return Posting{}, ErrInvalidURL
}

func boardPath(link *url.URL) (string, string) {
	parts := strings.Split(strings.Trim(link.Path, "/"), "/")
	if len(parts) < 2 || !slugFormat.MatchString(parts[0]) {
		return "", ""
	}
	slug := strings.ToLower(parts[0])
	switch link.Hostname() {
	case "boards.greenhouse.io", "job-boards.greenhouse.io":
		if len(parts) == 3 && parts[1] == "jobs" {
			return Greenhouse, slug
		}
	case "jobs.lever.co":
		if len(parts) == 2 {
			return Lever, slug
		}
	case "jobs.ashbyhq.com":
		if len(parts) == 2 {
			return Ashby, slug
		}
	}
	return "", ""
}
