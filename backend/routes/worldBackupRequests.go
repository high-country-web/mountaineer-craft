package routes

import (
	"backend/utils"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// Reserve both limits atomically so concurrent clicks/accounts cannot flood Discord.
// A failed/ambiguous delivery keeps only the initial one-minute reservation.
var reserveWorldRequest = redis.NewScript(`
for i, key in ipairs(KEYS) do
 local ttl = redis.call('PTTL', key)
 if ttl > 0 then return {i, ttl} end
end
for _, key in ipairs(KEYS) do redis.call('SET', key, ARGV[1], 'PX', 60000) end
return {0, 0}
`)
var finishWorldRequest = redis.NewScript(`
for i, key in ipairs(KEYS) do
 if redis.call('GET', key) ~= ARGV[1] then return 0 end
end
redis.call('PEXPIRE', KEYS[1], 86400000)
redis.call('PEXPIRE', KEYS[2], 900000)
return 1
`)

type worldBackupRequests struct {
	channel, token, guild string
	client                *http.Client
}

func newWorldBackupRequests() *worldBackupRequests {
	return &worldBackupRequests{
		channel: strings.TrimSpace(os.Getenv("WORLD_BACKUP_REQUEST_CHANNEL_ID")),
		token:   strings.TrimSpace(os.Getenv("WORLD_BACKUP_REQUEST_BOT_TOKEN")),
		guild:   strings.TrimSpace(os.Getenv("DISCORD_REQUIRED_GUILD_ID")),
		client:  &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (w *worldBackupRequests) configured() bool {
	return w.token != "" && discordAccountID.MatchString(w.channel) && discordAccountID.MatchString(w.guild)
}

func (w *worldBackupRequests) keys(user string) []string {
	prefix := "world-backup:requests:v1:" + w.guild
	return []string{prefix + ":user:" + user, prefix + ":recent"}
}

func (w *worldBackupRequests) status(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if !w.configured() {
		c.JSON(200, gin.H{"configured": false, "next_request_at": nil, "cooldown": "none"})
		return
	}
	if utils.Rdb == nil {
		c.JSON(503, gin.H{"error": "requests_unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	keys := w.keys(c.MustGet("discord_session").(discordSession).User.ID)
	userTTL, err := utils.Rdb.PTTL(ctx, keys[0]).Result()
	if err != nil {
		c.JSON(503, gin.H{"error": "requests_unavailable"})
		return
	}
	recentTTL, err := utils.Rdb.PTTL(ctx, keys[1]).Result()
	if err != nil {
		c.JSON(503, gin.H{"error": "requests_unavailable"})
		return
	}
	cooldown := "none"
	wait := time.Duration(0)
	if userTTL > 0 {
		cooldown, wait = "user", userTTL
	}
	if recentTTL > wait {
		cooldown, wait = "recent", recentTTL
	}
	var next *time.Time
	if wait > 0 {
		at := time.Now().UTC().Add(wait)
		next = &at
	}
	c.JSON(200, gin.H{"configured": true, "next_request_at": next, "cooldown": cooldown})
}

func (w *worldBackupRequests) request(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if !w.configured() || utils.Rdb == nil {
		c.JSON(503, gin.H{"error": "requests_unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	user := c.MustGet("discord_session").(discordSession).User.ID
	keys := w.keys(user)
	nonce := rand.Text()
	reserved, err := reserveWorldRequest.Run(ctx, utils.Rdb, keys, nonce).Int64Slice()
	if err != nil || len(reserved) != 2 {
		c.JSON(503, gin.H{"error": "requests_unavailable"})
		return
	}
	if reserved[0] != 0 {
		wait := time.Duration(reserved[1]) * time.Millisecond
		reason := "recent"
		if reserved[0] == 1 {
			reason = "user"
		}
		c.Header("Retry-After", strconv.FormatInt((reserved[1]+999)/1000, 10))
		c.JSON(429, gin.H{"error": "request_cooldown", "cooldown": reason, "next_request_at": time.Now().UTC().Add(wait)})
		return
	}
	if err := w.notify(ctx, user); err != nil {
		// Never log HTTP request errors: they may contain provider URLs/credentials.
		log.Printf("[ERROR] World backup request notification failed channel=%s: %v", w.channel, err)
		c.JSON(503, gin.H{"error": "notification_unconfirmed"})
		return
	}
	completed, err := finishWorldRequest.Run(ctx, utils.Rdb, keys, nonce).Int()
	if err != nil || completed != 1 {
		// Delivery succeeded, so tell the member the truth even if persistence failed.
		log.Print("[ERROR] World backup request delivered but cooldown could not be extended")
	}
	next := time.Now().UTC().Add(24 * time.Hour)
	c.JSON(202, gin.H{"configured": true, "next_request_at": next, "cooldown": "user"})
}

func (w *worldBackupRequests) notify(ctx context.Context, user string) error {
	admins := []string{}
	mentions := []string{}
	for _, value := range strings.Split(os.Getenv("ADMIN_DISCORD_IDS"), ",") {
		id := strings.TrimSpace(value)
		if !discordAccountID.MatchString(id) {
			continue
		}
		admins = append(admins, id)
		mentions = append(mentions, "<@"+id+">")
		if len(admins) == 20 {
			break
		}
	}
	content := fmt.Sprintf("%s\n**World download update requested**\nRequested by <@%s> (Discord ID: %s).\nReview the request in the website admin dashboard and choose when to create the backup. This request has not started a backup.", strings.Join(mentions, " "), user, user)
	payload, _ := json.Marshal(map[string]any{
		"content":          content,
		"allowed_mentions": map[string]any{"parse": []string{}, "users": admins},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, discordAPI+"/channels/"+w.channel+"/messages", bytes.NewReader(payload))
	if err != nil {
		return errors.New("invalid notification configuration")
	}
	req.Header.Set("Authorization", "Bot "+w.token)
	req.Header.Set("Content-Type", "application/json")
	response, err := w.client.Do(req)
	if err != nil {
		return errors.New("Discord connection or timeout failure")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Discord HTTP %d", response.StatusCode)
	}
	var message struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&message) != nil || !discordAccountID.MatchString(message.ID) {
		return errors.New("Discord delivery confirmation unavailable")
	}
	return nil
}
