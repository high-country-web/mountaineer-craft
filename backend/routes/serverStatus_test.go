package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const statusTestServerUUID = "11111111-1111-4111-8111-111111111111"

func TestStatusResolvesOnlyServerAfterUnscoped400(t *testing.T) {
	counts, discoveries, logins := 0, 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/datapoint":
			counts++
			if r.URL.Query().Get("server") == "" {
				w.WriteHeader(400)
				return
			}
			if r.URL.Query().Get("server") != statusTestServerUUID || r.URL.Query().Get("type") != "PLAYERS_ONLINE" {
				t.Error("incorrect scoped request")
			}
			json.NewEncoder(w).Encode(map[string]any{"type": "PLAYERS_ONLINE", "value": 7})
		case "/v1/networkMetadata":
			discoveries++
			if _, err := r.Cookie("auth"); err != nil {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"servers": []any{map[string]string{"serverUUID": statusTestServerUUID}}})
		case "/auth/login":
			logins++
			http.SetCookie(w, &http.Cookie{Name: "auth", Value: "test-session", Path: "/"})
			w.Write([]byte(`{"success":true}`))
		default:
			t.Error("unexpected request")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	p := newPlanStatusClient(server.URL, "test", "test", "")
	status, err := p.status(context.Background())
	if err != nil || status.PlayersOnline != 7 {
		t.Fatalf("status %+v: %v", status, err)
	}
	if counts != 2 || discoveries != 2 || logins != 1 {
		t.Fatalf("counts=%d discoveries=%d logins=%d", counts, discoveries, logins)
	}
	if _, err = p.status(context.Background()); err != nil {
		t.Fatal(err)
	}
	if counts != 2 {
		t.Fatal("successful response was not cached")
	}
}

func TestStatusDoesNotGuessBetweenServers(t *testing.T) {
	for _, servers := range []string{`[]`, `[{"serverUUID":"11111111-1111-4111-8111-111111111111"},{"serverUUID":"22222222-2222-4222-8222-222222222222"}]`, `[{"serverUUID":"not-a-uuid"}]`} {
		t.Run(servers, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.URL.Path == "/v1/datapoint" {
					w.WriteHeader(400)
					return
				}
				fmt.Fprintf(w, `{"servers":%s}`, servers)
			}))
			defer server.Close()
			p := newPlanStatusClient(server.URL, "test", "test", "")
			if _, err := p.status(context.Background()); err == nil || !strings.Contains(err.Error(), "PLAN_SERVER_ID") {
				t.Fatalf("expected actionable error: %v", err)
			}
			if requests != 2 {
				t.Fatal("unexpected extra retries")
			}
			p.status(context.Background())
			if requests != 2 {
				t.Fatal("failure backoff lost")
			}
		})
	}
}

func TestStatusPreservesDefaultScopeAndExplicitSelection(t *testing.T) {
	for _, tc := range []struct {
		name, configured string
		reject           bool
	}{
		{"network scope", "", false},
		{"explicit scope", statusTestServerUUID, false},
		{"explicit 400", statusTestServerUUID, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/datapoint" {
					t.Error("unexpected server discovery")
					w.WriteHeader(500)
					return
				}
				if r.URL.Query().Get("server") != tc.configured {
					t.Error("server scope changed")
				}
				if tc.reject {
					w.WriteHeader(400)
					return
				}
				w.Write([]byte(`{"type":"PLAYERS_ONLINE","value":0}`))
			}))
			defer server.Close()
			p := newPlanStatusClient(server.URL, "test", "test", tc.configured)
			status, err := p.status(context.Background())
			if (err != nil) != tc.reject || status.PlayersOnline != 0 {
				t.Fatalf("status %+v: %v", status, err)
			}
		})
	}
}
