package routes

import (
	"backend/utils"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const discordAPI = "https://discord.com/api/v10"
const discordInvite = "https://links.mountaineercraft.net/discord"

var discordHTTP = &http.Client{Timeout: 10 * time.Second}
var errDiscordUnauthorized = errors.New("discord authorization expired")
var errSessionMissing = errors.New("session missing")

type discordUser struct {
	ID       string  `json:"id"`
	Username string  `json:"username"`
	Avatar   *string `json:"avatar"`
	Email    *string `json:"email"`
}

type discordSession struct {
	AccessToken string      `json:"access_token"`
	User        discordUser `json:"user"`
}

// Discord credentials stay in Redis, never in browser-visible JWT claims.
var saveDiscordSession = func(ctx context.Context, id string, session discordSession, ttl time.Duration) error {
	if utils.Rdb == nil {
		return errors.New("redis unavailable")
	}
	data, err := json.Marshal(session)
	if err != nil {
		return err
	}
	return utils.Rdb.Set(ctx, "discord:session:"+id, data, ttl).Err()
}

var loadDiscordSession = func(ctx context.Context, id string) (discordSession, error) {
	var session discordSession
	if utils.Rdb == nil {
		return session, errors.New("redis unavailable")
	}
	data, err := utils.Rdb.Get(ctx, "discord:session:"+id).Bytes()
	if errors.Is(err, redis.Nil) {
		return session, errSessionMissing
	}
	if err != nil {
		return session, err
	}
	err = json.Unmarshal(data, &session)
	return session, err
}

var deleteDiscordSession = func(ctx context.Context, id string) error {
	if utils.Rdb == nil {
		return errors.New("redis unavailable")
	}
	return utils.Rdb.Del(ctx, "discord:session:"+id).Err()
}

func discordGet(ctx context.Context, accessToken, endpoint string, target any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		err := discordGetAttempt(ctx, accessToken, endpoint, target)
		var limited *discordRateLimitError
		if !errors.As(err, &limited) {
			return err
		}
		retry := attempt == 0 && limited.delay > 0 && limited.delay <= 3*time.Second
		log.Printf("[WARN] Discord API rate limited: %v attempt=%d retry=%t", limited, attempt+1, retry)
		if !retry {
			return err
		}
		timer := time.NewTimer(limited.delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return errors.New("discord retry exhausted")
}

type discordRateLimitError struct {
	delay                                                         time.Duration
	route                                                         string
	retryAfter                                                    float64
	global                                                        bool
	scope, bucket, limit, remaining, resetAfter, ray, contentType string
	code                                                          int
	jsonBody                                                      bool
}

func (e *discordRateLimitError) Error() string {
	return fmt.Sprintf("discord returned status 429 method=GET route=%q retry_after_seconds=%g global=%t scope=%q bucket=%q limit=%q remaining=%q reset_after_seconds=%q code=%d cf_ray=%q content_type=%q json_body=%t",
		e.route, e.retryAfter, e.global, e.scope, e.bucket, e.limit, e.remaining, e.resetAfter, e.code, e.ray, e.contentType, e.jsonBody)
}

// Only allowlisted diagnostic headers, bounded and quoted when logged. Never log
// authorization headers, OAuth tokens, complete response bodies, or user profiles.
func discordDiagnosticHeader(resp *http.Response, name string) string {
	value := resp.Header.Get(name)
	if len(value) > 128 {
		value = value[:128]
	}
	return value
}

func discordGetAttempt(ctx context.Context, accessToken, endpoint string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discordAPI+endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := discordHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return errDiscordUnauthorized
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		var limit struct {
			RetryAfter float64 `json:"retry_after"`
			Global     bool    `json:"global"`
			Code       int     `json:"code"`
		}
		decoded := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&limit) == nil
		if !decoded || math.IsNaN(limit.RetryAfter) || math.IsInf(limit.RetryAfter, 0) || limit.RetryAfter < 0 {
			limit.RetryAfter = 0
		}
		if seconds, err := strconv.ParseFloat(resp.Header.Get("Retry-After"), 64); err == nil && !math.IsNaN(seconds) && !math.IsInf(seconds, 0) && seconds > limit.RetryAfter {
			limit.RetryAfter = seconds
		}
		limited := &discordRateLimitError{
			route: req.URL.EscapedPath(), retryAfter: limit.RetryAfter,
			global:      limit.Global || resp.Header.Get("X-RateLimit-Global") == "true",
			scope:       discordDiagnosticHeader(resp, "X-RateLimit-Scope"),
			bucket:      discordDiagnosticHeader(resp, "X-RateLimit-Bucket"),
			limit:       discordDiagnosticHeader(resp, "X-RateLimit-Limit"),
			remaining:   discordDiagnosticHeader(resp, "X-RateLimit-Remaining"),
			resetAfter:  discordDiagnosticHeader(resp, "X-RateLimit-Reset-After"),
			ray:         discordDiagnosticHeader(resp, "CF-Ray"),
			contentType: discordDiagnosticHeader(resp, "Content-Type"),
			code:        limit.Code, jsonBody: decoded,
		}
		// Longer limits fail closed; never retry before Discord permits it.
		if limit.RetryAfter > 0 && limit.RetryAfter <= 3 {
			limited.delay = time.Duration(math.Ceil(limit.RetryAfter * float64(time.Second)))
		}
		return limited
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("discord returned status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(target)
}

func discordMembership(ctx context.Context, accessToken string) (bool, error) {
	requiredGuild := os.Getenv("DISCORD_REQUIRED_GUILD_ID")
	if requiredGuild == "" {
		return false, errors.New("required guild is not configured")
	}
	// Discord returns up to 200 guilds, the maximum for a non-bot user.
	var guilds []struct {
		ID string `json:"id"`
	}
	if err := discordGet(ctx, accessToken, "/users/@me/guilds?limit=200", &guilds); err != nil {
		return false, err
	}
	if guilds == nil {
		return false, errors.New("invalid guild response")
	}
	for _, guild := range guilds {
		if guild.ID == requiredGuild {
			return true, nil
		}
	}
	return false, nil
}
