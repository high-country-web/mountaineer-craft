package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
)

func joinDiscordGuild(ctx context.Context, userID, accessToken string) error {
	token := os.Getenv("DISCORD_OAUTH_BOT_TOKEN")
	guild := os.Getenv("DISCORD_REQUIRED_GUILD_ID")
	if token == "" || !discordAccountID.MatchString(userID) || !discordAccountID.MatchString(guild) {
		return errors.New("Discord join is not configured")
	}
	payload, _ := json.Marshal(map[string]string{"access_token": accessToken})
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, discordAPI+"/guilds/"+guild+"/members/"+userID, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bot "+token)
	req.Header.Set("Content-Type", "application/json")
	response, err := discordHTTP.Do(req)
	if err != nil {
		return errors.New("Discord join unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusNoContent {
		return errors.New("Discord join failed")
	}
	return nil
}
