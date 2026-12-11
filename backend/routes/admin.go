package routes

import (
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

func isAdmin(id string) bool {
	if !discordAccountID.MatchString(id) {
		return false
	}
	for _, allowed := range strings.Split(os.Getenv("ADMIN_DISCORD_IDS"), ",") {
		if strings.TrimSpace(allowed) == id {
			return true
		}
	}
	return false
}

func requireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		value, _ := c.Get("discord_session")
		session, ok := value.(discordSession)
		if !ok || !isAdmin(session.User.ID) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "admin_required"})
			return
		}
		c.Next()
	}
}

func adminRoutes(parent *gin.Engine) {
	admin := parent.Group("/admin", RequireSession(), RequireDiscordMember(), requireAdmin())
	storage := newStorageControl()
	stats := newPanelStatsClient()
	backups := newBackupControl()
	admin.GET("/world-backup", backups.handle)
	admin.POST("/world-backup", backups.handle)
	admin.GET("/users", websiteUsers)
	admin.GET("/users/:id", websiteUserDetails)
	admin.GET("/storage", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		report, _, scanErr := storage.fetch(c.Request.Context(), http.MethodGet)
		if scanErr != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "storage_unavailable"})
			return
		}
		current, err := stats.fetch(c.Request.Context())
		var resources *serverStats
		if err == nil {
			resources = &current
		}
		c.JSON(http.StatusOK, gin.H{"stats": resources, "scan": report})
	})
	admin.POST("/storage/scan", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		report, status, err := storage.fetch(c.Request.Context(), http.MethodPost)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "storage_not_configured"})
			return
		}
		if status == http.StatusConflict {
			c.JSON(http.StatusConflict, gin.H{"error": "scan_running_or_cooling_down"})
			return
		}
		c.JSON(http.StatusAccepted, report)
	})
}
