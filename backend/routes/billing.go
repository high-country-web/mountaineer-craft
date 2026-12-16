package routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

// Billing records are persistent PostgreSQL data, separate from expiring login sessions.
type billingStore interface {
	get(context.Context, string) (string, error)
	put(context.Context, string, string) error
	once(context.Context, string, string, time.Duration) (bool, error)
	unlocked(context.Context, string) (bool, error)
	grant(context.Context, string, string, bool) error
}

type billingService struct {
	stylePrice                                                          string
	styleLinks                                                          *minecraftAccounts
	key, webhookSecret, downloadPrice, donationPrice, origin, namespace string
	live, liveDownloads                                                 bool
	worlds                                                              *worldDownloads
	configErr                                                           error
	endpoint                                                            string
	http                                                                *http.Client
	store                                                               billingStore
}

func newBillingService() *billingService {
	b := &billingService{
		stylePrice:    strings.TrimSpace(os.Getenv("STRIPE_STYLE_PRICE_ID")),
		styleLinks:    newMinecraftAccounts(),
		worlds:        newWorldDownloads(),
		liveDownloads: strings.EqualFold(strings.TrimSpace(os.Getenv("WORLD_DOWNLOADS_LIVE_ENABLED")), "true"),
		key:           strings.TrimSpace(os.Getenv("STRIPE_SECRET_KEY")),
		webhookSecret: strings.TrimSpace(os.Getenv("STRIPE_WEBHOOK_SECRET")),
		downloadPrice: strings.TrimSpace(os.Getenv("STRIPE_DOWNLOAD_PRICE_ID")),
		donationPrice: strings.TrimSpace(os.Getenv("STRIPE_DONATION_PRICE_ID")),
		origin:        strings.TrimRight(strings.TrimSpace(os.Getenv("WEBSITE_URL")), "/"),
		endpoint:      "https://api.stripe.com/v1", store: postgresBillingStore{websiteDB},
		http: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
	}
	if b.origin == "" {
		b.origin = "https://mountaineercraft.net"
	}
	b.live = strings.HasPrefix(b.key, "sk_live_") || strings.HasPrefix(b.key, "rk_live_")
	b.namespace = "billing:v1:test:"
	if b.live {
		b.namespace = "billing:v1:live:"
	}
	u, err := url.Parse(b.origin)
	validOrigin := err == nil && u.Host != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || (!b.live && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")))
	if (!b.live && !strings.HasPrefix(b.key, "sk_test_") && !strings.HasPrefix(b.key, "rk_test_")) || !strings.HasPrefix(b.webhookSecret, "whsec_") || !stripePriceID.MatchString(b.downloadPrice) || !stripePriceID.MatchString(b.donationPrice) || !validOrigin {
		b.configErr = errors.New("billing not configured")
	}
	return b
}

var stripePriceID = regexp.MustCompile(`^price_[A-Za-z0-9]+$`)
var stripeSessionID = regexp.MustCompile(`^cs_(test|live)_[A-Za-z0-9]+$`)
var checkoutRequestID = regexp.MustCompile(`^[a-fA-F0-9-]{36}$`)

func (b *billingService) stripeRequest(ctx context.Context, method, route string, form url.Values, idempotency string, result any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, b.endpoint+route, body)
	if err != nil {
		return errors.New("invalid billing request")
	}
	req.SetBasicAuth(b.key, "")
	req.Header.Set("Stripe-Version", stripe.APIVersion)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if idempotency != "" {
		req.Header.Set("Idempotency-Key", idempotency)
	}
	response, err := b.http.Do(req)
	if err != nil {
		return errors.New("Stripe connection unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var failure struct {
			Error struct {
				Code  string `json:"code"`
				Param string `json:"param"`
				Type  string `json:"type"`
			} `json:"error"`
		}
		json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&failure)
		return fmt.Errorf("Stripe returned HTTP %d (type=%s, code=%s, parameter=%s)", response.StatusCode, safeStripeErrorField(failure.Error.Type), safeStripeErrorField(failure.Error.Code), safeStripeErrorField(failure.Error.Param))
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil || json.Unmarshal(data, result) != nil {
		return errors.New("invalid Stripe response")
	}
	return nil
}

var stripeErrorField = regexp.MustCompile(`^[A-Za-z0-9_\[\]]{0,100}$`)

func safeStripeErrorField(value string) string {
	if stripeErrorField.MatchString(value) {
		return value
	}
	return "redacted"
}

type billingRecord struct {
	Created int64  `json:"created,omitempty"`
	User    string `json:"user"`
	Kind    string `json:"kind"`
	Amount  int64  `json:"amount"`
	Monthly bool   `json:"monthly"`
	Price   string `json:"price"`
	Paid    bool   `json:"paid"`
}

type billingSession struct {
	Created       int64             `json:"created"`
	ID            string            `json:"id"`
	URL           string            `json:"url"`
	Customer      string            `json:"customer"`
	PaymentIntent string            `json:"payment_intent"`
	Status        string            `json:"status"`
	PaymentStatus string            `json:"payment_status"`
	Mode          string            `json:"mode"`
	Currency      string            `json:"currency"`
	Amount        int64             `json:"amount_total"`
	Live          bool              `json:"livemode"`
	Reference     string            `json:"client_reference_id"`
	Metadata      map[string]string `json:"metadata"`
	Items         struct {
		Data []struct {
			Quantity int64 `json:"quantity"`
			Price    struct {
				ID string `json:"id"`
			} `json:"price"`
		} `json:"data"`
	} `json:"line_items"`
}

func (b *billingService) customer(ctx context.Context, user string) (string, error) {
	key := b.namespace + "customer:" + user
	id, err := b.store.get(ctx, key)
	if err != nil || id != "" {
		return id, err
	}
	var customer struct {
		ID string `json:"id"`
	}
	if err = b.stripeRequest(ctx, "POST", "/customers", url.Values{"metadata[discord_id]": {user}, "metadata[application]": {"mountaineer-craft"}}, b.namespace+"customer:"+user, &customer); err != nil {
		log.Printf("[ERROR] Stripe customer creation: %v", err)
		return "", err
	}
	if !strings.HasPrefix(customer.ID, "cus_") {
		return "", errors.New("invalid Stripe customer")
	}
	if _, err = b.store.once(ctx, key, customer.ID, 0); err != nil {
		return "", err
	}
	return b.store.get(ctx, key)
}

// Preserve the customer's chosen billing email. Prefill is optional, so a
// failed lookup leaves email collection to Stripe Checkout.
func (b *billingService) prefillEmail(ctx context.Context, session discordSession, customerID string) {
	if session.User.Email == nil || *session.User.Email == "" || !strings.HasPrefix(customerID, "cus_") {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	path := "/customers/" + url.PathEscape(customerID)
	var customer struct {
		ID       string            `json:"id"`
		Email    string            `json:"email"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := b.stripeRequest(ctx, "GET", path, nil, "", &customer); err != nil {
		log.Printf("[WARN] Stripe email lookup skipped: %v", err)
		return
	}
	if customer.ID != customerID || customer.Email != "" || customer.Metadata["discord_id"] != session.User.ID || customer.Metadata["application"] != "mountaineer-craft" {
		return
	}
	// Recheck Discord before saving a potentially stale session address in Stripe.
	var profile struct {
		ID       string `json:"id"`
		Email    string `json:"email"`
		Verified bool   `json:"verified"`
	}
	if err := discordGet(ctx, session.AccessToken, "/users/@me", &profile); err != nil || profile.ID != session.User.ID || !profile.Verified || profile.Email != *session.User.Email {
		return
	}
	if err := b.stripeRequest(ctx, "POST", path, url.Values{"email": {profile.Email}}, "", &struct{}{}); err != nil {
		log.Printf("[WARN] Stripe email prefill skipped: %v", err)
	}
}

func checkoutURL(raw, host string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == host && u.User == nil
}

func (b *billingService) downloadsCheckoutEnabled() bool {
	return b.configErr == nil && (!b.live || (b.liveDownloads && b.worlds != nil))
}

func (b *billingService) checkout(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if b.configErr != nil {
		c.JSON(503, gin.H{"error": "billing_not_configured"})
		return
	}
	var input struct {
		Kind      string `json:"kind"`
		Amount    int64  `json:"amount_cents"`
		Monthly   bool   `json:"monthly"`
		RequestID string `json:"request_id"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	if c.ShouldBindJSON(&input) != nil || !checkoutRequestID.MatchString(input.RequestID) || (input.Kind != "downloads" && input.Kind != "donation" && input.Kind != "style") || (input.Kind == "style" && (input.Monthly || input.Amount < 150 || input.Amount > 100000)) || (input.Kind == "downloads" && (input.Monthly || input.Amount != 0)) || (input.Kind == "donation" && (input.Amount < 100 || input.Amount > 100000)) {
		c.JSON(400, gin.H{"error": "invalid_checkout"})
		return
	}
	if input.Kind == "downloads" && !b.downloadsCheckoutEnabled() {
		c.JSON(409, gin.H{"error": "downloads_coming_soon"})
		return
	}
	login := c.MustGet("discord_session").(discordSession)
	user := login.User.ID
	ctx, cancel := context.WithTimeout(c.Request.Context(), 35*time.Second)
	defer cancel()
	if input.Kind == "downloads" {
		unlocked, err := b.store.unlocked(ctx, b.namespace+"downloads:"+user)
		if err != nil {
			c.JSON(503, gin.H{"error": "purchase_lookup_unavailable"})
			return
		}
		if unlocked {
			c.JSON(409, gin.H{"error": "already_unlocked"})
			return
		}
	}
	allowed, err := b.store.once(ctx, b.namespace+"checkout-limit:"+user, "1", 5*time.Second)
	if err != nil {
		c.JSON(503, gin.H{"error": "checkout_limit_unavailable"})
		return
	}
	if !allowed {
		c.Header("Retry-After", "5")
		c.JSON(429, gin.H{"error": "checkout_rate_limited"})
		return
	}
	priceID := b.downloadPrice
	if input.Kind == "style" {
		if !b.stylesEnabled() {
			c.JSON(503, gin.H{"error": "billing_not_configured"})
			return
		}
		priceID = b.stylePrice
		links, e := b.styleLinks.readLinks(ctx)
		if e != nil || links[user] == "" {
			c.JSON(409, gin.H{"error": "link_required"})
			return
		}
		var available bool
		if e = websiteDB.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM style_purchases WHERE scope=$1 AND owner_id=$2 AND remaining>0 AND NOT revoked)", b.namespace, user).Scan(&available); e != nil {
			c.Status(503)
			return
		}
		if available {
			c.JSON(409, gin.H{"error": "selections_remaining"})
			return
		}
	}
	if input.Kind == "donation" {
		priceID = b.donationPrice
	}
	var price struct {
		ID       string `json:"id"`
		Active   bool   `json:"active"`
		Currency string `json:"currency"`
		Amount   *int64 `json:"unit_amount"`
		Product  string `json:"product"`
		Type     string `json:"type"`
		Live     bool   `json:"livemode"`
	}
	if err = b.stripeRequest(ctx, "GET", "/prices/"+priceID, nil, "", &price); err != nil {
		log.Printf("[ERROR] Stripe price lookup: %v", err)
		c.JSON(503, gin.H{"error": "price_lookup_failed"})
		return
	}
	if price.ID != priceID || !price.Active || price.Currency != "usd" || price.Live != b.live || price.Type != "one_time" || !strings.HasPrefix(price.Product, "prod_") {
		c.JSON(503, gin.H{"error": "price_configuration_invalid"})
		return
	}
	if input.Kind == "downloads" && (price.Amount == nil || *price.Amount != 500) {
		c.JSON(503, gin.H{"error": "price_configuration_invalid"})
		return
	}
	if input.Kind == "downloads" && b.live {
		archives, err := b.worlds.listArchives(ctx)
		if err != nil || len(archives) == 0 {
			c.JSON(503, gin.H{"error": "downloads_unavailable"})
			return
		}
	}
	customer, err := b.customer(ctx, user)
	if err != nil {
		c.JSON(503, gin.H{"error": "customer_unavailable"})
		return
	}
	b.prefillEmail(ctx, login, customer)
	record := billingRecord{User: user, Kind: input.Kind, Amount: input.Amount, Monthly: input.Monthly, Price: priceID}
	form := url.Values{"mode": {"payment"}, "customer": {customer}, "client_reference_id": {user}, "metadata[application]": {"mountaineer-craft"}, "metadata[kind]": {input.Kind}, "success_url": {b.origin + "/support?checkout=success&session_id={CHECKOUT_SESSION_ID}"}, "cancel_url": {b.origin + "/support?checkout=cancelled"}, "line_items[0][quantity]": {"1"}, "allowed_payment_method_types[0]": {"card"}}
	form.Set("adaptive_pricing[enabled]", "false")
	if input.Kind == "downloads" {
		record.Amount = 500
		form.Set("line_items[0][price]", priceID)
	} else {
		form.Set("line_items[0][price_data][currency]", "usd")
		form.Set("line_items[0][price_data][unit_amount]", fmt.Sprint(input.Amount))
		form.Set("line_items[0][price_data][product]", price.Product)
		if input.Monthly {
			form.Set("mode", "subscription")
			form.Set("line_items[0][price_data][recurring][interval]", "month")
			form.Set("subscription_data[metadata][discord_id]", user)
			form.Set("subscription_data[metadata][application]", "mountaineer-craft")
		}
	}
	var session billingSession
	if err = b.stripeRequest(ctx, "POST", "/checkout/sessions", form, "mc-checkout:"+user+":"+input.RequestID, &session); err != nil || !stripeSessionID.MatchString(session.ID) || session.Live != b.live || !checkoutURL(session.URL, "checkout.stripe.com") {
		if err != nil {
			log.Printf("[ERROR] Stripe checkout: %v", err)
		} else {
			log.Print("[ERROR] Stripe checkout: invalid session or checkout URL")
		}
		c.JSON(503, gin.H{"error": "checkout_unavailable"})
		return
	}
	data, _ := json.Marshal(record)
	if b.store.put(ctx, b.namespace+"checkout:"+session.ID, string(data)) != nil {
		c.JSON(503, gin.H{"error": "checkout_save_failed"})
		return
	}
	c.JSON(200, gin.H{"url": session.URL})
}

func (b *billingService) record(ctx context.Context, id string) (*billingRecord, error) {
	if !stripeSessionID.MatchString(id) {
		return nil, errors.New("invalid session ID")
	}
	data, err := b.store.get(ctx, b.namespace+"checkout:"+id)
	if err != nil || data == "" {
		return nil, err
	}
	var record billingRecord
	if json.Unmarshal([]byte(data), &record) != nil || !discordAccountID.MatchString(record.User) || (record.Kind != "downloads" && record.Kind != "donation" && record.Kind != "style") {
		return nil, errors.New("invalid billing record")
	}
	return &record, nil
}

func (b *billingService) fulfill(ctx context.Context, id string, record *billingRecord) (string, error) {
	var session billingSession
	if err := b.stripeRequest(ctx, "GET", "/checkout/sessions/"+id+"?expand[]=line_items", nil, "", &session); err != nil {
		return "", err
	}
	mode := "payment"
	if record.Monthly {
		mode = "subscription"
	}
	if session.ID != id || session.Live != b.live || session.Reference != record.User || session.Metadata["application"] != "mountaineer-craft" || session.Metadata["kind"] != record.Kind || session.Mode != mode {
		return "", errors.New("checkout verification failed")
	}
	if session.Status == "expired" {
		return "expired", nil
	}
	if session.Status != "complete" || session.PaymentStatus != "paid" {
		return "pending", nil
	}
	if session.Currency != "usd" || session.Amount != record.Amount || len(session.Items.Data) != 1 || session.Items.Data[0].Quantity != 1 {
		return "", errors.New("payment amount verification failed")
	}
	if record.Kind == "downloads" && (record.Amount != 500 || record.Monthly || session.Items.Data[0].Price.ID != record.Price) {
		return "", errors.New("download price verification failed")
	}
	if record.Kind == "style" && (record.Monthly || record.Amount < 150 || record.Amount > 100000 || session.PaymentIntent == "") {
		return "", errors.New("invalid style purchase")
	}
	if session.PaymentIntent != "" {
		if err := b.store.put(ctx, b.namespace+"intent:"+session.PaymentIntent, id); err != nil {
			return "", err
		}
		var intent struct {
			Charge *struct {
				Refunded bool `json:"refunded"`
				Disputed bool `json:"disputed"`
			} `json:"latest_charge"`
		}
		if err := b.stripeRequest(ctx, "GET", "/payment_intents/"+url.PathEscape(session.PaymentIntent)+"?expand[]=latest_charge", nil, "", &intent); err != nil {
			return "", err
		}
		if intent.Charge == nil {
			return "", errors.New("paid charge unavailable")
		}
		if intent.Charge.Refunded || intent.Charge.Disputed {
			if record.Kind == "style" {
				return "reversed", b.stylePayment(ctx, id, record, false)
			}
			if record.Kind == "downloads" {
				if err := b.store.grant(ctx, b.namespace+"downloads:"+record.User, id, false); err != nil {
					return "", err
				}
			}
			return "reversed", nil
		}
		reversed, err := b.store.get(ctx, b.namespace+"reversed:"+session.PaymentIntent)
		if err != nil {
			return "", err
		}
		if reversed != "" {
			if record.Kind == "style" {
				return "reversed", b.stylePayment(ctx, id, record, false)
			}
			return "reversed", nil
		}
	}
	if record.Kind == "downloads" {
		if session.PaymentIntent == "" {
			return "", errors.New("download payment intent missing")
		}
		if err := b.store.grant(ctx, b.namespace+"downloads:"+record.User, id, true); err != nil {
			return "", err
		}
	}
	if record.Kind == "style" {
		if err := b.stylePayment(ctx, id, record, true); err != nil {
			return "", err
		}
	}
	record.Created = session.Created
	record.Paid = true
	data, _ := json.Marshal(record)
	if err := b.store.put(ctx, b.namespace+"checkout:"+id, string(data)); err != nil {
		return "", err
	}
	return "paid", nil
}

func (b *billingService) webhookHandler(c *gin.Context) {
	if b.configErr != nil {
		c.JSON(503, gin.H{"error": "billing_not_configured"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	payload, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.Status(400)
		return
	}
	event, err := webhook.ConstructEventWithOptions(payload, c.GetHeader("Stripe-Signature"), b.webhookSecret, webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true})
	if err != nil || event.Livemode != b.live {
		c.Status(400)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 35*time.Second)
	defer cancel()
	switch string(event.Type) {
	case "invoice.paid":
		var invoice stripe.Invoice
		if json.Unmarshal(event.Data.Raw, &invoice) != nil {
			c.Status(400)
			return
		}
		if invoice.BillingReason != "subscription_cycle" || invoice.Parent == nil || invoice.Parent.SubscriptionDetails == nil || invoice.Customer == nil || invoice.Currency != "usd" || invoice.AmountPaid <= 0 || invoice.ID == "" {
			break
		}
		meta := invoice.Parent.SubscriptionDetails.Metadata
		user := meta["discord_id"]
		if meta["application"] != "mountaineer-craft" || !discordAccountID.MatchString(user) {
			break
		}
		customer, e := b.store.get(ctx, b.namespace+"customer:"+user)
		if e != nil {
			c.Status(503)
			return
		}
		if customer == "" || customer != invoice.Customer.ID {
			break
		}
		renewal, _ := json.Marshal(billingRecord{Kind: "donation", User: user, Paid: true, Monthly: true, Created: event.Created, Amount: invoice.AmountPaid})
		if b.store.put(ctx, b.namespace+"renewal:"+invoice.ID, string(renewal)) != nil {
			c.Status(503)
			return
		}
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		var session struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(event.Data.Raw, &session) != nil {
			c.Status(400)
			return
		}
		record, err := b.record(ctx, session.ID)
		if err != nil {
			c.Status(503)
			return
		}
		if record != nil {
			if _, err = b.fulfill(ctx, session.ID, record); err != nil {
				c.Status(503)
				return
			}
		}
	case "charge.refunded", "charge.dispute.created":
		var charge struct {
			Intent   string `json:"payment_intent"`
			Refunded bool   `json:"refunded"`
		}
		if json.Unmarshal(event.Data.Raw, &charge) != nil {
			c.Status(400)
			return
		}
		if string(event.Type) == "charge.refunded" && !charge.Refunded {
			break
		}
		if charge.Intent == "" {
			break
		}
		if b.store.put(ctx, b.namespace+"reversed:"+charge.Intent, "1") != nil {
			c.Status(503)
			return
		}
		id, err := b.store.get(ctx, b.namespace+"intent:"+charge.Intent)
		if err != nil {
			c.Status(503)
			return
		}
		if id != "" {
			record, err := b.record(ctx, id)
			if err != nil {
				c.Status(503)
				return
			}
			if record != nil && record.Kind == "style" && b.stylePayment(ctx, id, record, false) != nil {
				c.Status(503)
				return
			}
			if record != nil && record.Kind == "downloads" {
				if b.store.grant(ctx, b.namespace+"downloads:"+record.User, id, false) != nil {
					c.Status(503)
					return
				}
			}
		}
	}
	c.Status(200)
}

// Test credentials may be deployed on the production host, but only designated
// administrators may use that environment's member-facing billing endpoints.
func (b *billingService) restrictSandbox() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !b.live {
			value, _ := c.Get("discord_session")
			session, ok := value.(discordSession)
			if !ok || !isAdmin(session.User.ID) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "sandbox_admin_required"})
				return
			}
		}
		c.Next()
	}
}

func billingRoutes(parent *gin.Engine) {
	b := newBillingService()
	b.styleRoutes(parent)
	worlds := b.worlds
	parent.POST("/billing/webhook", b.webhookHandler)
	parent.GET("/billing/config", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(200, gin.H{"configured": b.configErr == nil, "sandbox": !b.live, "styles_enabled": b.stylesEnabled(), "downloads_ready": worlds != nil, "downloads_checkout_enabled": b.downloadsCheckoutEnabled()})
	})
	member := parent.Group("/billing", RequireSession(), RequireDiscordMember(), b.restrictSandbox())
	member.POST("/checkout", b.checkout)
	member.GET("/downloads", b.requireDownloadPurchase(), func(c *gin.Context) { worlds.library(c, !b.live) })
	member.POST("/download", b.requireDownloadPurchase(), worlds.download)
	member.GET("/account", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		user := c.MustGet("discord_session").(discordSession).User.ID
		unlocked, err := b.store.unlocked(ctx, b.namespace+"downloads:"+user)
		if err != nil {
			c.JSON(503, gin.H{"error": "billing_unavailable"})
			return
		}
		customer, err := b.store.get(ctx, b.namespace+"customer:"+user)
		if err != nil {
			c.JSON(503, gin.H{"error": "billing_unavailable"})
			return
		}
		c.JSON(200, gin.H{"downloads_unlocked": unlocked, "has_customer": customer != ""})
	})
	member.GET("/status", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 35*time.Second)
		defer cancel()
		id := c.Query("session_id")
		if !stripeSessionID.MatchString(id) {
			c.JSON(400, gin.H{"error": "invalid_session"})
			return
		}
		record, err := b.record(ctx, id)
		if err != nil {
			c.JSON(503, gin.H{"error": "billing_unavailable"})
			return
		}
		if record == nil || record.User != c.MustGet("discord_session").(discordSession).User.ID {
			c.JSON(404, gin.H{"error": "checkout_not_found"})
			return
		}
		if b.configErr != nil {
			c.JSON(503, gin.H{"error": "billing_not_configured"})
			return
		}
		status, err := b.fulfill(ctx, id, record)
		if err != nil {
			c.JSON(503, gin.H{"error": "verification_unavailable"})
			return
		}
		c.JSON(200, gin.H{"status": status, "kind": record.Kind})
	})
	member.POST("/portal", func(c *gin.Context) {
		if b.configErr != nil {
			c.JSON(503, gin.H{"error": "billing_not_configured"})
			return
		}
		user := c.MustGet("discord_session").(discordSession).User.ID
		ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
		defer cancel()
		customer, err := b.store.get(ctx, b.namespace+"customer:"+user)
		if err != nil {
			c.JSON(503, gin.H{"error": "billing_unavailable"})
			return
		}
		if customer == "" {
			c.JSON(404, gin.H{"error": "customer_not_found"})
			return
		}
		var portal struct {
			URL string `json:"url"`
		}
		err = b.stripeRequest(ctx, "POST", "/billing_portal/sessions", url.Values{"customer": {customer}, "return_url": {b.origin + "/support"}}, "", &portal)
		if err != nil || !checkoutURL(portal.URL, "billing.stripe.com") {
			c.JSON(503, gin.H{"error": "portal_unavailable"})
			return
		}
		c.JSON(200, gin.H{"url": portal.URL})
	})
}
