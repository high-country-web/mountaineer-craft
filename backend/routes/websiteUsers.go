package routes

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

const websiteUserPrefix = "website:users:v1:"

// Separate from expiring OAuth sessions. No access tokens or email in this directory.
func recordWebsiteLogin(ctx context.Context, user discordUser) error {
	avatar := ""
	if user.Avatar != nil {
		avatar = *user.Avatar
	}
	_, err := websiteDB.ExecContext(ctx, `INSERT INTO website_users(id,username,avatar,first_login,last_login,login_count)
VALUES($1,$2,$3,now(),now(),1) ON CONFLICT(id) DO UPDATE SET
username=excluded.username,avatar=excluded.avatar,first_login=coalesce(website_users.first_login,excluded.first_login),
last_login=excluded.last_login,login_count=website_users.login_count+1`, user.ID, user.Username, avatar)
	return err
}

func recordMinecraftLink(ctx context.Context, id, uuid string, checkedAt time.Time) error {
	_, err := websiteDB.ExecContext(ctx, `INSERT INTO website_users(id,minecraft_uuid,link_checked_at) VALUES($1,$2,$3)
ON CONFLICT(id) DO UPDATE SET minecraft_uuid=excluded.minecraft_uuid,link_checked_at=excluded.link_checked_at
WHERE website_users.link_checked_at IS NULL OR website_users.link_checked_at <= excluded.link_checked_at`, id, uuid, checkedAt)
	return err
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
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	u, err := scanUser(websiteDB.QueryRowContext(ctx, userQuery+" AND id=$1", id))
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(404, gin.H{"error": "user_not_found"})
		return
	}
	if err != nil {
		c.JSON(503, gin.H{"error": "users_unavailable"})
		return
	}
	c.JSON(200, u)
}

const userQuery = `SELECT id,username,first_login,last_login,login_count,minecraft_uuid,link_checked_at FROM website_users WHERE first_login IS NOT NULL`

func scanUser(row interface{ Scan(...any) error }) (websiteUser, error) {
	var u websiteUser
	var first, last time.Time
	var checked sql.NullTime
	err := row.Scan(&u.ID, &u.Username, &first, &last, &u.LoginCount, &u.MinecraftUUID, &checked)
	u.FirstLogin = first.UTC().Format(time.RFC3339)
	u.LastLogin = last.UTC().Format(time.RFC3339)
	if checked.Valid {
		u.LinkCheckedAt = checked.Time.UTC().Format(time.RFC3339)
	}
	return u, err
}

func websiteUsers(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	page, err := strconv.Atoi(c.DefaultQuery("page", "0"))
	if err != nil || page < 0 || page > 100000 {
		c.JSON(400, gin.H{"error": "invalid_page"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	fail := func() { c.JSON(503, gin.H{"error": "users_unavailable"}) }
	var total int64
	if websiteDB.QueryRowContext(ctx, "SELECT count(*) FROM website_users WHERE first_login IS NOT NULL").Scan(&total) != nil {
		fail()
		return
	}
	rows, err := websiteDB.QueryContext(ctx, userQuery+" ORDER BY last_login DESC,id DESC LIMIT 50 OFFSET $1", page*50)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	users := make([]websiteUser, 0, 50)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			fail()
			return
		}
		users = append(users, u)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	c.JSON(200, gin.H{"users": users, "total": total, "page": page})
}
