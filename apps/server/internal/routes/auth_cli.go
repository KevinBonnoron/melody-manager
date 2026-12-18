package routes

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/security"
)

const (
	cliCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	cliPairLifetime = 5 * time.Minute
	cliMaxPending   = 4096
	cliMaxSources   = 4096
)

type cliPair struct {
	code         string
	expires      time.Time
	userID       string
	sessionID    string
	tokenKeyHash [sha256.Size]byte
	redeeming    bool
}

type cliRate struct {
	until                    time.Time
	starts, approvals, polls int
}

type cliPairing struct {
	mu        sync.Mutex
	pending   map[[32]byte]*cliPair
	codes     map[string][32]byte
	rates     map[string]*cliRate
	nextClean time.Time
}

func registerCLIPairing(se *core.ServeEvent) *cliPairing {
	p := &cliPairing{pending: make(map[[32]byte]*cliPair), codes: make(map[string][32]byte), rates: make(map[string]*cliRate)}
	se.Router.POST("/api/auth/cli/start", p.start)
	se.Router.POST("/api/auth/cli/poll", p.poll)
	se.Router.POST("/api/auth/cli/approve", p.approve)
	return p
}

func (p *cliPairing) clean(now time.Time) {
	if now.Before(p.nextClean) {
		return
	}
	p.nextClean = now.Add(time.Minute)
	for key, pair := range p.pending {
		if !now.Before(pair.expires) {
			delete(p.codes, pair.code)
			delete(p.pending, key)
		}
	}
	for source, rate := range p.rates {
		if !now.Before(rate.until) {
			delete(p.rates, source)
		}
	}
}

func (p *cliPairing) allowed(source, action string, now time.Time) bool {
	rate := p.rates[source]
	if rate != nil && !now.Before(rate.until) {
		*rate = cliRate{until: now.Add(time.Minute)}
	}
	if rate == nil {
		if len(p.rates) >= cliMaxSources {
			return false
		}
		rate = &cliRate{until: now.Add(time.Minute)}
		p.rates[source] = rate
	}
	switch action {
	case "start":
		rate.starts++
		return rate.starts <= 10
	case "approve":
		rate.approvals++
		return rate.approvals <= 15
	default:
		rate.polls++
		return rate.polls <= 180
	}
}

func (p *cliPairing) start(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	p.mu.Lock()
	now := time.Now()
	p.clean(now)
	if !p.allowed(e.RealIP(), "start", now) || len(p.pending) >= cliMaxPending {
		p.mu.Unlock()
		return e.TooManyRequestsError("too many pairing requests", nil)
	}
	var secret [32]byte
	rand.Read(secret[:])
	deviceCode := base64.RawURLEncoding.EncodeToString(secret[:])
	key := sha256.Sum256([]byte(deviceCode))
	plain := security.RandomStringWithAlphabet(8, cliCodeAlphabet)
	for _, exists := p.codes[plain]; exists; _, exists = p.codes[plain] {
		plain = security.RandomStringWithAlphabet(8, cliCodeAlphabet)
	}
	p.pending[key] = &cliPair{code: plain, expires: now.Add(cliPairLifetime)}
	p.codes[plain] = key
	p.mu.Unlock()
	return e.JSON(http.StatusOK, map[string]any{"deviceCode": deviceCode, "userCode": plain[:4] + "-" + plain[4:], "expiresIn": int(cliPairLifetime.Seconds()), "interval": 2})
}

func (p *cliPairing) approve(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	if e.Auth == nil || currentSessionID(e) == "" {
		return e.UnauthorizedError("authentication required", nil)
	}
	var body struct {
		UserCode string `json:"userCode"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("invalid or expired code", nil)
	}
	code := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(body.UserCode, " ", ""), "-", ""))
	p.mu.Lock()
	now := time.Now()
	p.clean(now)
	if !p.allowed(e.RealIP(), "approve", now) {
		p.mu.Unlock()
		return e.TooManyRequestsError("too many pairing requests", nil)
	}
	key, ok := p.codes[code]
	pair := p.pending[key]
	if !ok || !now.Before(pair.expires) {
		p.mu.Unlock()
		return e.BadRequestError("invalid or expired code", nil)
	}
	pair.userID = e.Auth.Id
	pair.sessionID = currentSessionID(e)
	pair.tokenKeyHash = sha256.Sum256([]byte(e.Auth.TokenKey()))
	delete(p.codes, code)
	pair.code = ""
	p.mu.Unlock()
	return e.NoContent(http.StatusNoContent)
}

var errCLIExpired = errors.New("pairing expired")

func (p *cliPairing) poll(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	var body struct {
		DeviceCode string `json:"deviceCode"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.JSON(http.StatusGone, map[string]string{"message": "pairing expired"})
	}
	key := sha256.Sum256([]byte(body.DeviceCode))
	p.mu.Lock()
	now := time.Now()
	p.clean(now)
	if !p.allowed(e.RealIP(), "poll", now) {
		p.mu.Unlock()
		return e.TooManyRequestsError("too many pairing requests", nil)
	}
	pair := p.pending[key]
	if pair == nil || pair.redeeming || !now.Before(pair.expires) {
		p.mu.Unlock()
		return e.JSON(http.StatusGone, map[string]string{"message": "pairing expired"})
	}
	if pair.userID == "" {
		p.mu.Unlock()
		return e.JSON(http.StatusOK, map[string]string{"status": "pending"})
	}
	pair.redeeming = true
	p.mu.Unlock()
	var token string
	err := e.App.RunInTransaction(func(tx core.App) error {
		source, err := tx.FindRecordById(userSessionsCollection, pair.sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return errCLIExpired
		}
		if err != nil {
			return err
		}
		if source.GetString("user") != pair.userID || !source.GetDateTime("expiresAt").Time().After(time.Now()) {
			return errCLIExpired
		}
		user, err := tx.FindRecordById("users", pair.userID)
		if errors.Is(err, sql.ErrNoRows) {
			return errCLIExpired
		}
		if err != nil {
			return err
		}
		if sha256.Sum256([]byte(user.TokenKey())) != pair.tokenKeyHash {
			return errCLIExpired
		}
		session, err := newAuthSession(tx, user, e)
		if err != nil {
			return err
		}
		unsigned, err := user.NewAuthToken()
		if err != nil {
			return err
		}
		signed, expires, err := signAuthSession(user, unsigned, session.Id)
		if err != nil {
			return err
		}
		token = signed
		session.Set("expiresAt", expires)
		if err := tx.Save(session); err != nil {
			return err
		}
		return nil
	})
	expired := errors.Is(err, errCLIExpired)
	p.mu.Lock()
	if err == nil || expired || !time.Now().Before(pair.expires) {
		delete(p.pending, key)
	} else {
		pair.redeeming = false
	}
	p.mu.Unlock()
	if expired {
		return e.JSON(http.StatusGone, map[string]string{"message": "pairing expired"})
	}
	if err != nil {
		return e.InternalServerError("pairing unavailable", nil)
	}
	return e.JSON(http.StatusOK, map[string]string{"status": "approved", "token": token})
}
