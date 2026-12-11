package routes

import (
	"backend/utils"
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const websiteUserPrefix = "website:users:v1:"

// Separate from expiring OAuth sessions. No access tokens or email in this directory.
func recordWebsiteLogin(ctx context.Context, user discordUser) error {
	if utils.Rdb == nil {
		return errors.New("user database unavailable")
	}
	now := time.Now().UTC()
	key := websiteUserPrefix + user.ID
	avatar := ""
	if user.Avatar != nil {
		avatar = *user.Avatar
	}
	_, err := utils.Rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSetNX(ctx, key, "first_login", now.Format(time.RFC3339))
		p.HSet(ctx, key, "id", user.ID, "username", user.Username, "avatar", avatar, "last_login", now.Format(time.RFC3339))
		p.HIncrBy(ctx, key, "login_count", 1)
		p.ZAdd(ctx, websiteUserPrefix+"index", redis.Z{Score: float64(now.UnixMilli()), Member: user.ID})
		return nil
	})
	return err
}

func recordMinecraftLink(ctx context.Context, id, uuid string, checkedAt time.Time) error {
	if utils.Rdb == nil {
		return errors.New("user database unavailable")
	}
	return utils.Rdb.HSet(ctx, websiteUserPrefix+id, "minecraft_uuid", uuid, "link_checked_at", checkedAt.UTC().Format(time.RFC3339)).Err()
}

type websiteUser struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	FirstLogin    string `json:"first_login"`
	LastLogin     string `json:"last_login"`
	LoginCount    int64  `json:"login_count"`
	MinecraftUUID string `json:"minecraft_uuid"`
	LinkCheckedAt string `json:"link_checked_at"`
}

func websiteUserDetails(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	id := c.Param("id")
	if !discordAccountID.MatchString(id) {
		c.JSON(400, gin.H{"error": "invalid_user_id"})
		return
	}
	if utils.Rdb == nil {
		c.JSON(503, gin.H{"error": "users_unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	row, err := utils.Rdb.HGetAll(ctx, websiteUserPrefix+id).Result()
	if err != nil {
		c.JSON(503, gin.H{"error": "users_unavailable"})
		return
	}
	if row["first_login"] == "" {
		c.JSON(404, gin.H{"error": "user_not_found"})
		return
	}
	c.JSON(200, websiteUserFromRow(row))
}

func websiteUserFromRow(row map[string]string) websiteUser {
	count, _ := strconv.ParseInt(row["login_count"], 10, 64)
	return websiteUser{ID: row["id"], Username: row["username"], FirstLogin: row["first_login"], LastLogin: row["last_login"], LoginCount: count, MinecraftUUID: row["minecraft_uuid"], LinkCheckedAt: row["link_checked_at"]}
}

func websiteUsers(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	page, err := strconv.Atoi(c.DefaultQuery("page", "0"))
	if err != nil || page < 0 || page > 100000 {
		c.JSON(400, gin.H{"error": "invalid_page"})
		return
	}
	if utils.Rdb == nil {
		c.JSON(503, gin.H{"error": "users_unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	index := websiteUserPrefix + "index"
	ids, err := utils.Rdb.ZRevRange(ctx, index, int64(page)*50, int64(page)*50+49).Result()
	if err != nil {
		c.JSON(503, gin.H{"error": "users_unavailable"})
		return
	}
	total, err := utils.Rdb.ZCard(ctx, index).Result()
	if err != nil {
		c.JSON(503, gin.H{"error": "users_unavailable"})
		return
	}
	commands := make([]*redis.MapStringStringCmd, len(ids))
	if len(ids) > 0 {
		_, err = utils.Rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
			for i, id := range ids {
				commands[i] = p.HGetAll(ctx, websiteUserPrefix+id)
			}
			return nil
		})
	}
	if err != nil {
		c.JSON(503, gin.H{"error": "users_unavailable"})
		return
	}
	users := make([]websiteUser, 0, len(ids))
	for _, command := range commands {
		users = append(users, websiteUserFromRow(command.Val()))
	}
	c.JSON(200, gin.H{"users": users, "total": total, "page": page})
}
