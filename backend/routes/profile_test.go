package routes

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestCombinedMemberProfileKeepsDiscordOnMinecraftFailure(t *testing.T) {
	for _, include := range []bool{false, true} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		url := "/me"
		if include {
			url += "?include=minecraft"
		}
		c.Request = httptest.NewRequest("GET", url, nil)
		var session discordSession
		session.User.ID = "123456789012345678"
		session.User.Username = "test-member"
		c.Set("discord_session", session)
		memberProfile(&minecraftAccounts{err: errors.New("Panel unavailable")}, nil)(c)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		var result map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result["in_guild"] != true || result["username"] != "test-member" {
			t.Fatal("lost verified Discord session")
		}
		if include {
			account, ok := result["minecraft"].(map[string]any)
			if !ok || account["status"] != "unavailable" {
				t.Fatalf("wrong Minecraft fallback: %+v", result)
			}
		} else {
			if _, ok := result["minecraft"]; ok {
				t.Fatal("lightweight session unexpectedly loaded Minecraft")
			}
		}
	}
}

func TestProfileLockWaitHonorsCancellation(t *testing.T) {
	var mu sync.Mutex
	mu.Lock()
	defer mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if err := lockProfileContext(ctx, &mu); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("profile blocked on another request")
	}
}
