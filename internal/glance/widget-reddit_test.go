package glance

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type redditTestTransport func(*http.Request) (*http.Response, error)

func (transport redditTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestRedditAppAuth(t *testing.T) {
	const userAgent = "linux:glance-test:1.0 (by /u/example)"
	for _, tc := range []struct {
		name       string
		userAgent  string
		wantAgent  string
		tokenError bool
	}{
		{name: "identified OAuth client", userAgent: userAgent, wantAgent: userAgent},
		{name: "legacy configuration", wantAgent: "glance-test/1.0"},
		{name: "rejected credentials", userAgent: userAgent, wantAgent: userAgent, tokenError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var widget redditWidget
			config := fmt.Sprintf("subreddit: sysadmin\napp-auth:\n  name: glance-test\n  id: fixture-id\n  secret: fixture-secret\n  user-agent: %q\n", tc.userAgent)
			if err := yaml.Unmarshal([]byte(config), &widget); err != nil {
				t.Fatal(err)
			}
			if err := widget.initialize(); err != nil {
				t.Fatal(err)
			}

			tokenRequests, listingRequests := 0, 0
			widget.Proxy.client = &http.Client{Transport: redditTestTransport(func(request *http.Request) (*http.Response, error) {
				if got := request.UserAgent(); got != tc.wantAgent {
					t.Errorf("User-Agent = %q, want %q", got, tc.wantAgent)
				}
				status := http.StatusOK
				var body string
				switch request.URL.Host + request.URL.Path {
				case "www.reddit.com/api/v1/access_token":
					tokenRequests++
					id, secret, ok := request.BasicAuth()
					if request.Method != http.MethodPost || !ok || id != "fixture-id" || secret != "fixture-secret" {
						t.Error("invalid OAuth token request")
					}
					if err := request.ParseForm(); err != nil || request.PostForm.Get("grant_type") != "client_credentials" {
						t.Errorf("invalid OAuth grant: %v", err)
					}
					body = `{"access_token":"fixture-token","expires_in":3600}`
					if tc.tokenError {
						status = http.StatusUnauthorized
						body = `{"error":"invalid_client"}`
					}
				case "oauth.reddit.com/r/sysadmin/hot.json":
					listingRequests++
					if request.Method != http.MethodGet || request.Header.Get("Authorization") != "Bearer fixture-token" {
						t.Error("listing request did not use the OAuth token")
					}
					body = `{"data":{"children":[{"data":{"title":"fixture post","permalink":"/r/sysadmin/comments/a/","is_self":true}}]}}`
				default:
					return nil, fmt.Errorf("unexpected request: %s", request.URL)
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}

			if tc.tokenError {
				if _, err := widget.fetchSubredditPosts(); err == nil || !strings.Contains(err.Error(), "status code 401") {
					t.Fatalf("expected OAuth error, got %v", err)
				}
				if tokenRequests != 1 || listingRequests != 0 {
					t.Fatalf("got %d token and %d listing requests after rejection", tokenRequests, listingRequests)
				}
				return
			}

			for range 2 {
				posts, err := widget.fetchSubredditPosts()
				if err != nil {
					t.Fatal(err)
				}
				if len(posts) != 1 || posts[0].Title != "fixture post" {
					t.Fatalf("unexpected posts: %+v", posts)
				}
			}
			if tokenRequests != 1 || listingRequests != 2 {
				t.Errorf("got %d token and %d listing requests, want 1 and 2", tokenRequests, listingRequests)
			}
		})
	}
}
