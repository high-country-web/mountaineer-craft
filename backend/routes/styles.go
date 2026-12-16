package routes

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"
)

const styleSchema = `
CREATE TABLE IF NOT EXISTS style_purchases (
 scope text NOT NULL, receipt text NOT NULL, owner_id text NOT NULL,
 cents integer, remaining integer NOT NULL CHECK(remaining BETWEEN 0 AND 3),
 recorded_by text, created_at timestamptz NOT NULL DEFAULT now(),
 revoked boolean NOT NULL DEFAULT false, PRIMARY KEY(scope,receipt));
CREATE INDEX IF NOT EXISTS style_owner ON style_purchases(scope,owner_id);
CREATE TABLE IF NOT EXISTS style_requests (
 id bigserial PRIMARY KEY, scope text NOT NULL, owner_id text NOT NULL,
 uuid text NOT NULL, receipt text NOT NULL, tag text NOT NULL, nickname text NOT NULL,
 color text NOT NULL, tag_color text NOT NULL, status text NOT NULL,
 reviewer text, created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(scope,receipt) REFERENCES style_purchases(scope,receipt));
CREATE UNIQUE INDEX IF NOT EXISTS style_pending ON style_requests(scope,owner_id) WHERE status='pending';
CREATE INDEX IF NOT EXISTS style_history ON style_requests(scope,owner_id,id DESC);`

func (b *billingService) stylePayment(ctx context.Context, id string, r *billingRecord, paid bool) error {
	// A reversal may arrive before the first fulfillment. Never resurrect a revoked receipt.
	_, err := websiteDB.ExecContext(ctx, `INSERT INTO style_purchases(scope,receipt,owner_id,cents,remaining,revoked)
 VALUES($1,$2,$3,$4,3,$5) ON CONFLICT(scope,receipt) DO UPDATE SET revoked=true WHERE excluded.revoked`, b.namespace, id, r.User, r.Amount, !paid)
	return err
}

type nameStyle struct {
	Tag      string `json:"tag"`
	Nick     string `json:"nickname"`
	Color    string `json:"color"`
	TagColor string `json:"tag_color"`
}
type styleInput struct {
	nameStyle
	Remaining *int   `json:"remaining"`
	Action    string `json:"action"`
	ID        int64  `json:"id"`
}

var styleText = regexp.MustCompile(`^[a-zA-Z0-9_]{0,16}$`)
var styleColor = regexp.MustCompile(`^[0-9a-f]$`)
var staffName = regexp.MustCompile(`(?i)^(owner|admin|administrator|moderator|mod|staff|helper|operator|op|server|banned|trusted)$`)

func (s nameStyle) valid(admin bool) bool {
	return styleText.MatchString(s.Tag) && styleText.MatchString(s.Nick) && styleColor.MatchString(s.Color) && styleColor.MatchString(s.TagColor) &&
		(admin || (s.Color == s.TagColor && !staffName.MatchString(s.Tag) && !staffName.MatchString(s.Nick)))
}

const styleJoin = ` FROM style_requests r JOIN style_purchases p USING(scope,receipt) WHERE r.scope=$1 AND r.owner_id=$2 AND NOT p.revoked `

func (b *billingService) styleAccount(c *gin.Context) {
	user := c.MustGet("discord_session").(discordSession).User.ID
	admin := c.Param("id") != ""
	owner := user
	if admin {
		owner = c.Param("id")
	}
	if !discordAccountID.MatchString(owner) {
		c.Status(400)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	fail := func() { c.JSON(503, gin.H{"error": "styles_unavailable"}) }
	if c.Request.Method == "GET" {
		var result []byte
		err := websiteDB.QueryRowContext(ctx, `SELECT json_build_object(
 'enabled',$4::boolean,
 'donations',(SELECT coalesce(json_agg(json_build_object('cents',d->'amount','monthly',d->'monthly','date',d->'created','reversed',EXISTS(
 SELECT FROM billing_records i JOIN billing_records v ON v.record_key=$1||'reversed:'||substr(i.record_key,length($1||'intent:')+1)
 WHERE i.record_key LIKE $1||'intent:%' AND i.value=substr(k,length($1||'checkout:')+1)
 )) ORDER BY (d->>'created')::bigint DESC NULLS LAST),'[]') FROM
 (SELECT record_key k,CASE WHEN record_key LIKE $1||'checkout:%' OR record_key LIKE $1||'renewal:%' THEN value::jsonb END d FROM billing_records) payments
 WHERE d->>'user'=$2 AND d->>'kind'='donation' AND d->>'paid'='true' AND $3),
 'remaining',coalesce(sum(remaining) FILTER(WHERE NOT revoked),0),
 'purchases',coalesce(json_agg(json_build_object('legacy',recorded_by IS NOT NULL,'remaining',remaining,'revoked',revoked,'cents',cents,'date',created_at) ORDER BY created_at DESC),'[]'),
 'current',(SELECT json_build_object('tag',tag,'nickname',nickname,'color',color,'tag_color',tag_color) `+styleJoin+` AND status='applied' ORDER BY id DESC LIMIT 1),
 'latest',(SELECT json_build_object('status',status,'tag',tag,'nickname',nickname,'color',color,'tag_color',tag_color) `+styleJoin+` ORDER BY id DESC LIMIT 1))
 FROM style_purchases WHERE scope=$1 AND owner_id=$2`, b.namespace, owner, !admin, b.stylesEnabled()).Scan(&result)
		if err != nil {
			fail()
			return
		}
		c.Data(200, "application/json", result)
		return
	}
	var in styleInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	if c.ShouldBindJSON(&in) != nil || !in.valid(admin) {
		c.JSON(400, gin.H{"error": "invalid_style"})
		return
	}
	if admin && (in.Remaining == nil || *in.Remaining < 0 || *in.Remaining > 3) {
		c.Status(400)
		return
	}
	if !admin && in.Action != "request" || admin && in.Action != "legacy" {
		c.Status(400)
		return
	}
	uuid := ""
	if !admin {
		links, err := b.styleLinks.readLinks(ctx)
		if err != nil {
			fail()
			return
		}
		uuid = links[owner]
		if uuid == "" {
			c.JSON(409, gin.H{"error": "link_required"})
			return
		}
	}
	tx, err := websiteDB.BeginTx(ctx, nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	var account string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM website_users WHERE id=$1 FOR UPDATE", owner).Scan(&account); err != nil {
		fail()
		return
	}
	var receipt, status string
	var reviewer any
	if admin {
		receipt = "legacy:" + owner
		res, e := tx.ExecContext(ctx, `INSERT INTO style_purchases(scope,owner_id,receipt,remaining,recorded_by) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, b.namespace, owner, receipt, *in.Remaining, user)
		if e != nil {
			fail()
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			c.JSON(409, gin.H{"error": "already_imported"})
			return
		}
		status = "applied"
		reviewer = user
	} else {
		var current nameStyle
		err = tx.QueryRowContext(ctx, `SELECT tag,nickname,color,tag_color`+styleJoin+`AND status='applied' ORDER BY id DESC LIMIT 1`, b.namespace, owner).Scan(&current.Tag, &current.Nick, &current.Color, &current.TagColor)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			fail()
			return
		}
		if current == in.nameStyle || (err != nil && in.Tag == "" && in.Nick == "" && in.Color == "f") {
			c.JSON(409, gin.H{"error": "unchanged"})
			return
		}
		err = tx.QueryRowContext(ctx, `SELECT receipt FROM style_purchases WHERE scope=$1 AND owner_id=$2 AND NOT revoked AND remaining>0 ORDER BY created_at,receipt LIMIT 1 FOR UPDATE`, b.namespace, owner).Scan(&receipt)
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(409, gin.H{"error": "no_selections"})
			return
		}
		if err != nil {
			fail()
			return
		}
		status = "pending"
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO style_requests(scope,owner_id,uuid,receipt,tag,nickname,color,tag_color,status,reviewer)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`, b.namespace, owner, uuid, receipt, in.Tag, in.Nick, in.Color, in.TagColor, status, reviewer)
	if err != nil {
		fail()
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		c.JSON(409, gin.H{"error": "pending"})
		return
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (b *billingService) styleQueue(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	if c.Request.Method == "GET" {
		var data []byte
		err := websiteDB.QueryRowContext(ctx, `SELECT coalesce(json_agg(json_build_object('id',r.id,'user',r.owner_id,'uuid',uuid,'tag',tag,'nickname',nickname,'color',color,'tag_color',tag_color,'revoked',revoked,'username',u.username) ORDER BY r.id),'[]')
 FROM style_requests r JOIN style_purchases p USING(scope,receipt) JOIN website_users u ON u.id=r.owner_id WHERE scope=$1 AND status='pending'`, b.namespace).Scan(&data)
		if err != nil {
			c.Status(503)
			return
		}
		c.Data(200, "application/json", data)
		return
	}
	var in styleInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.ShouldBindJSON(&in) != nil || (in.Action != "applied" && in.Action != "declined") {
		c.Status(400)
		return
	}
	tx, err := websiteDB.BeginTx(ctx, nil)
	if err != nil {
		c.Status(503)
		return
	}
	defer tx.Rollback()
	var user, uuid, receipt string
	err = tx.QueryRowContext(ctx, `SELECT owner_id,uuid,receipt FROM style_requests WHERE scope=$1 AND id=$2 AND status='pending' FOR UPDATE`, b.namespace, in.ID).Scan(&user, &uuid, &receipt)
	if err != nil {
		c.Status(409)
		return
	}
	if in.Action == "applied" {
		links, e := b.styleLinks.readLinks(ctx)
		if e != nil || links[user] != uuid {
			c.Status(409)
			return
		}
		res, e := tx.ExecContext(ctx, `UPDATE style_purchases SET remaining=remaining-1 WHERE scope=$1 AND receipt=$2 AND NOT revoked AND remaining>0`, b.namespace, receipt)
		if e != nil {
			c.Status(503)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			c.Status(409)
			return
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE style_requests SET status=$1,reviewer=$2 WHERE id=$3", in.Action, c.MustGet("discord_session").(discordSession).User.ID, in.ID)
	if err != nil || tx.Commit() != nil {
		c.Status(503)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (b *billingService) stylesEnabled() bool {
	return b.configErr == nil && stripePriceID.MatchString(b.stylePrice) && b.styleLinks.err == nil
}

func (b *billingService) styleRoutes(parent *gin.Engine) {
	member := parent.Group("/styles", RequireSession(), RequireDiscordMember(), b.restrictSandbox())
	member.GET("", b.styleAccount)
	member.POST("", b.styleAccount)
	admin := member.Group("/admin", requireAdmin())
	admin.GET("", b.styleQueue)
	admin.POST("", b.styleQueue)
	admin.GET("/:id", b.styleAccount)
	admin.POST("/:id", b.styleAccount)
}
