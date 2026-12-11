package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/platform/db"
)

type fixtureBoards struct {
	mu    sync.Mutex
	empty map[string]bool
	slug  string
}

func (fixture *fixtureBoards) RoundTrip(req *http.Request) (*http.Response, error) {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	host := req.URL.Hostname()
	var body string
	switch host {
	case "boards-api.greenhouse.io":
		body = `{"jobs":[{"id":11,"title":"Backend Engineer Intern","absolute_url":"https://job-boards.greenhouse.io/test/jobs/11?gh_src=sample","location":{"name":"Bengaluru, India"},"content":"&lt;p&gt;Build a Go service&lt;/p&gt;"}]}`
		if fixture.empty[host] {
			body = `{"jobs":[]}`
		}
	case "api.lever.co":
		body = `[{"id":"lever-22","text":"Backend Engineer Intern","hostedUrl":"https://jobs.lever.co/test/lever-22","categories":{"location":"Bengaluru, India"},"description":"<p>Build a Go service</p>"}]`
		if fixture.empty[host] {
			body = `[]`
		}
	case "api.ashbyhq.com":
		body = `{"jobs":[{"title":"Backend Engineer Intern","location":"Bengaluru, India","jobUrl":"https://jobs.ashbyhq.com/test/ashby-33","descriptionPlain":"Build a Go service","isListed":true}]}`
		if fixture.empty[host] {
			body = `{"jobs":[]}`
		}
	case "careers.example.test":
		body = `<rss version="2.0"><channel><item><guid>career-1</guid><title>Systems Intern</title><description>Build systems tools</description><link>https://careers.example.test/jobs/intern</link></item></channel></rss>`
	default:
		return nil, fmt.Errorf("unexpected board %s", host)
	}
	body = strings.ReplaceAll(body, "/test/", "/"+fixture.slug+"/")
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestNormalization(t *testing.T) {
	job, ok := cleanPosting(Posting{ExternalID: "1", Company: "Example", Title: "Backend Intern", Location: "Remote, India",
		Description: "&lt;p&gt;Build <strong>Go</strong> tools&lt;/p&gt;<script>ignore</script>",
		URL:         "https://jobs.example.test/job/?utm_medium=test&id=123#intro"})
	if !ok || job.SearchableDescription != "Build Go tools" || !job.Eligible ||
		job.Category != "backend" || job.URL != "https://jobs.example.test/job?id=123" {
		t.Fatalf("unexpected normalized job: %+v", job)
	}
	for _, link := range []string{"http://example.test/job", "https://127.0.0.1/job", "https://localhost/job", "https://example.test:8080/job"} {
		if _, err := publicURL(link); err == nil {
			t.Errorf("unsafe job URL was accepted: %s", link)
		}
	}
}

func TestOfficialPublicBoards(t *testing.T) {
	if os.Getenv("JOBPILOT_TEST_LIVE_BOARDS") != "1" {
		t.Skip("set JOBPILOT_TEST_LIVE_BOARDS=1 to check official public board responses")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client := NewPublicClient()
	defer client.CloseIdleConnections()
	connectors, err := Connectors(client, ProviderURLs{
		Greenhouse: "https://boards-api.greenhouse.io/v1/boards",
		Lever:      "https://api.lever.co/v0/postings",
		Ashby:      "https://api.ashbyhq.com/posting-api/job-board",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []Source{
		{Name: "Stripe", Slug: "stripe", Type: Greenhouse},
		{Name: "Palantir", Slug: "palantir", Type: Lever},
		{Name: "Supabase", Slug: "supabase", Type: Ashby},
	} {
		postings, err := connectors[source.Type].Poll(ctx, source)
		if err != nil {
			t.Fatalf("%s: %v", source.Type, err)
		}
		points := 0
		for _, posting := range postings {
			if _, ok := cleanPosting(posting); ok {
				points++
			}
		}
		if points == 0 {
			t.Fatalf("%s returned no valid postings", source.Type)
		}
		t.Logf("%s normalized %d of %d postings", source.Type, points, len(postings))
	}
}

func TestDiscoveryWithPostgresAndRedis(t *testing.T) {
	dsn, redisURL := os.Getenv("JOBPILOT_TEST_DATABASE_URL"), os.Getenv("JOBPILOT_TEST_REDIS_URL")
	if dsn == "" || redisURL == "" {
		t.Skip("set JOBPILOT_TEST_DATABASE_URL and JOBPILOT_TEST_REDIS_URL for the Docker integration suite")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(pool.Config().ConnConfig); err != nil {
		t.Fatal(err)
	}
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	cache := redis.NewClient(options)
	defer cache.Close()
	if err := cache.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	slug := fmt.Sprintf("test-%d", time.Now().UnixNano())
	transport := &fixtureBoards{empty: make(map[string]bool), slug: slug}
	service, err := NewService(NewRepository(pool), &http.Client{Transport: transport}, ProviderURLs{
		Greenhouse: "https://boards-api.greenhouse.io/v1/boards", Lever: "https://api.lever.co/v0/postings",
		Ashby: "https://api.ashbyhq.com/posting-api/job-board",
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	company := "Integration " + slug
	sources := make(map[string]Source)
	for _, kind := range []string{Greenhouse, Lever, Ashby, Career} {
		endpoint := ""
		if kind == Career {
			endpoint = "https://careers.example.test/feed.xml"
		}
		source, err := service.SaveSource(ctx, SourceInput{Name: company, Type: kind, Slug: slug, URL: endpoint, MaxRPM: 60, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		sources[kind] = source
		run, err := service.Poll(ctx, source.ID)
		if err != nil {
			t.Fatalf("poll %s: %v", kind, err)
		}
		want := 0
		if kind == Greenhouse || kind == Career {
			want = 1
		}
		if run.Fetched != 1 || run.Created != want {
			t.Fatalf("unexpected %s poll: %+v", kind, run)
		}
	}
	var count, links int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE company_name=$1`, company).Scan(&count); err != nil || count != 2 {
		t.Fatalf("expected two deduplicated jobs, got %d: %v", count, err)
	}
	var job string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM jobs WHERE company_name=$1 AND title='Backend Engineer Intern'`, company).Scan(&job); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_source_references WHERE job_id=$1`, job).Scan(&links); err != nil || links != 3 {
		t.Fatalf("expected three source references, got %d: %v", links, err)
	}
	relay := events.NewRelay(pool, cache, slog.Default(), 10*time.Millisecond)
	for range 2 {
		if delivered, err := relay.DeliverOne(ctx); err != nil || !delivered {
			t.Fatalf("outbox delivery returned %t: %v", delivered, err)
		}
	}
	messages, err := cache.XRange(ctx, events.Requests, "-", "+").Result()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, message := range messages {
		envelope, err := events.Decode(message.Values["event"].(string))
		if err != nil {
			t.Fatal(err)
		}
		if envelope.AggregateID == job {
			request, err := envelope.JDRequest()
			if err != nil || request.Description != "Build a Go service" {
				t.Fatalf("wrong event payload: %+v: %v", request, err)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("JD request not delivered")
	}
	if _, err := pool.Exec(ctx, "UPDATE outbox_events SET published_at=NULL WHERE aggregate_id=$1", job); err != nil {
		t.Fatal(err)
	}
	if delivered, err := relay.DeliverOne(ctx); err != nil || !delivered {
		t.Fatalf("outbox retry returned %t: %v", delivered, err)
	}
	size, err := cache.XLen(ctx, events.Requests).Result()
	if err != nil || size != int64(len(messages)) {
		t.Fatalf("outbox retry duplicated message: %d vs %d: %v", size, len(messages), err)
	}

	transport.mu.Lock()
	for _, host := range []string{"boards-api.greenhouse.io", "api.lever.co", "api.ashbyhq.com"} {
		transport.empty[host] = true
	}
	transport.mu.Unlock()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-time.After(time.Second):
	}
	for _, kind := range []string{Greenhouse, Lever, Ashby} {
		if _, err := service.Poll(ctx, sources[kind].ID); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := pool.QueryRow(ctx, "SELECT status FROM jobs WHERE id=$1", job).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if (kind == Ashby) != (status == "expired") {
			t.Fatalf("after empty %s board job has status %s", kind, status)
		}
	}

	transport.mu.Lock()
	transport.empty["boards-api.greenhouse.io"] = false
	transport.mu.Unlock()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-time.After(time.Second):
	}
	manual, err := service.AddURL(ctx, "https://job-boards.greenhouse.io/"+slug+"/jobs/11?utm_source=test")
	if err != nil || manual.Created {
		t.Fatalf("manual posting did not reuse the cross-source job: %v", err)
	}
	var manualJob struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(manual.Job, &manualJob); err != nil || manualJob.ID != job || manualJob.Status != "analyzing" {
		t.Fatalf("manual result should reactivate the existing job: %+v: %v", manualJob, err)
	}
	if _, err := service.AddURL(ctx, "https://unregistered.example.test/jobs/1"); err == nil {
		t.Fatal("accepted an unregistered career host")
	}
	before, err := service.repo.source(ctx, sources[Career].ID)
	if err != nil || before.LastPolledAt == nil {
		t.Fatalf("initial poll timestamp unavailable: %v", err)
	}
	scheduler, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); service.Schedule(scheduler, time.Second) }()
	defer func() { stop(); <-done }()
	for {
		after, err := service.repo.source(ctx, sources[Career].ID)
		if err != nil {
			t.Fatal(err)
		}
		if after.LastPolledAt != nil && after.LastPolledAt.After(*before.LastPolledAt) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("nothing was polled by the scheduler")
		case <-time.After(50 * time.Millisecond):
		}
	}
}
