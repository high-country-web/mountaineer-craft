package routes

import (
	"backend/utils"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type userLookupHook struct {
	row   map[string]string
	err   error
	calls int
}

func (h *userLookupHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h *userLookupHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *userLookupHook) ProcessHook(_ redis.ProcessHook) redis.ProcessHook {
	return func(_ context.Context, cmd redis.Cmder) error {
		h.calls++
		if h.err != nil {
			return h.err
		}
		cmd.(*redis.MapStringStringCmd).SetVal(h.row)
		return nil
	}
}

func TestAdminUserDetailsAccessAndLookup(t *testing.T) {
	const id = "123456789012345678"
	t.Setenv("ADMIN_DISCORD_IDS", id)
	original := utils.Rdb
	defer func() { utils.Rdb = original }()
	for _, tc := range []struct {
		name, actor, target string
		row                 map[string]string
		err                 error
		status, calls       int
	}{
		{name: "non-admin", actor: "999999999999999999", target: id, status: 403},
		{name: "invalid id", actor: id, target: "invalid", status: 400},
		{name: "missing user", actor: id, target: id, status: 404, calls: 1},
		{name: "database failure", actor: id, target: id, err: errors.New("unavailable"), status: 503, calls: 1},
		{name: "user details", actor: id, target: id, row: map[string]string{"id": id, "username": "member", "first_login": "2026-12-01T00:00:00Z", "last_login": "2026-12-10T00:00:00Z", "login_count": "4", "access_token": "must-not-return"}, status: 200, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hook := &userLookupHook{row: tc.row, err: tc.err}
			client := redis.NewClient(&redis.Options{Addr: "unused"})
			defer client.Close()
			client.AddHook(hook)
			utils.Rdb = client
			router := gin.New()
			router.Use(func(c *gin.Context) {
				var session discordSession
				session.User.ID = tc.actor
				c.Set("discord_session", session)
				c.Next()
			})
			router.GET("/admin/users/:id", requireAdmin(), websiteUserDetails)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("GET", "/admin/users/"+tc.target, nil))
			if response.Code != tc.status || hook.calls != tc.calls {
				t.Fatalf("status=%d calls=%d body=%s", response.Code, hook.calls, response.Body)
			}
			if strings.Contains(response.Body.String(), "must-not-return") {
				t.Fatal("returned unapproved database field")
			}
			if tc.status == 200 {
				var user websiteUser
				if err := json.Unmarshal(response.Body.Bytes(), &user); err != nil || user.ID != id || user.LoginCount != 4 {
					t.Fatalf("invalid user: %+v %v", user, err)
				}
			}
		})
	}
}
