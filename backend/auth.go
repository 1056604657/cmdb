package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/casbin/casbin/v2"
	"github.com/casbin/casbin/v2/model"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type User struct {
	ID              uint
	Name            string `gorm:"uniqueIndex"`
	Hash            string `json:"-"`
	Admin, Disabled bool
	Subject         *string `gorm:"uniqueIndex"`
}
type Session struct {
	ID      string `gorm:"primaryKey"`
	UID     uint
	Expires time.Time
}
type Audit struct {
	ID            uint
	Actor, Action string
	CreatedAt     time.Time
}
type Grant struct {
	User, Group, Role string
	Scope             uint
	Deny              bool
	Expires           *time.Time
}
type Policy struct {
	ID      uint
	Version uint
	Roles   map[string][]string `gorm:"serializer:json;type:jsonb"`
	Groups  map[string][]string `gorm:"serializer:json;type:jsonb"`
	Grants  []Grant             `gorm:"serializer:json;type:jsonb"`
}

var baseActions = []string{"asset.read", "relation.read", "asset.history.read", "asset.evidence.read", "coverage.read", "cloud.sync.run", "cloud.sync.schedule", "asset.owner.write", "cost.read", "cost.detail", "cost.export", "cost.sync", "cost.optimize", "cost.budget"}

var actions = append(baseActions, "security.baseline.read", "security.fix.plan", "security.fix.confirm", "security.feed.manage", "security.read", "security.packages.read", "security.inspect.run", "automation.read", "automation.playbook.run", "automation.shell.run", "automation.custom.run", "automation.output.read", "automation.schedule")

const rules = `[request_definition]
r = sub, dom, act
[policy_definition]
p = sub, dom, act, eft
[policy_effect]
e = some(where (p.eft == allow)) && !some(where (p.eft == deny))
[matchers]
m = r.sub == p.sub && r.dom == p.dom && r.act == p.act`

func effective(name string, p Policy) map[uint][]string {
	m, e := model.NewModelFromString(rules)
	must(e)
	acl, e := casbin.NewEnforcer(m)
	must(e)
	ids := map[uint]bool{}
	for _, g := range p.Grants {
		if (g.User != name && (g.Group == "" || !slices.Contains(p.Groups[g.Group], name))) || g.Expires != nil && !time.Now().Before(*g.Expires) {
			continue
		}
		effect := "allow"
		if g.Deny {
			effect = "deny"
		}
		for _, a := range p.Roles[g.Role] {
			_, e = acl.AddPolicy(name, txt(g.Scope), a, effect)
			must(e)
		}
		ids[g.Scope] = true
	}
	out := map[uint][]string{}
	for id := range ids {
		for _, a := range actions {
			ok, e := acl.Enforce(name, txt(id), a)
			must(e)
			if ok {
				out[id] = append(out[id], a)
			}
		}
		if !slices.Contains(out[id], "asset.read") {
			delete(out, id)
		}
	}
	return out
}

type principal struct {
	User
	Perm map[uint][]string
}

func who(c *gin.Context) principal { return c.MustGet("user").(principal) }
func (u principal) scopes(action string) []uint {
	var ids []uint
	for k, v := range u.Perm {
		if slices.Contains(v, action) {
			ids = append(ids, k)
		}
	}
	return ids
}
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func newUser(name, pw string) (User, error) {
	if strings.TrimSpace(name) == "" || len(pw) < 12 {
		return User{}, errors.New("username and password of 12-72 bytes required")
	}
	h, e := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return User{Name: name, Hash: string(h)}, e
}

// The session, disabled flag and policy are still read on every request.
// Cache only immutable Casbin results derived from the exact policy contents.
// Expiring grants (including denies) always require a fresh time check.
var decisions = struct {
	sync.RWMutex
	entries map[string]map[uint][]string
}{entries: make(map[string]map[uint][]string)}

func permissionsFor(name string, p Policy) map[uint][]string {
	for _, g := range p.Grants {
		if g.Expires != nil {
			return effective(name, p)
		}
	}
	key := digest(encoded([]any{name, p}))
	decisions.RLock()
	grants, ok := decisions.entries[key]
	decisions.RUnlock()
	if ok {
		return grants
	}
	grants = effective(name, p)
	decisions.Lock()
	if len(decisions.entries) >= 512 {
		clear(decisions.entries)
	}
	decisions.entries[key] = grants
	decisions.Unlock()
	return grants
}
func auth(c *gin.Context) {
	raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	var user User
	if !ok || db.Table("users").Select("users.*").Joins("JOIN sessions ON sessions.uid=users.id").Where("sessions.id=? AND expires>? AND NOT disabled", digest(raw), time.Now()).Take(&user).Error != nil {
		fail(c, 401)
		return
	}
	var p Policy
	must(db.First(&p).Error)
	c.Set("user", principal{user, permissionsFor(user.Name, p)})
	c.Next()
}

var verifier *oidc.IDTokenVerifier

func configure() {
	if issuer := os.Getenv("OIDC_ISSUER"); issuer != "" {
		id := os.Getenv("OIDC_CLIENT_ID")
		if id == "" || !strings.HasPrefix(issuer, "https://") {
			panic("OIDC configuration")
		}
		provider, e := oidc.NewProvider(context.Background(), issuer)
		must(e)
		verifier = provider.Verifier(&oidc.Config{ClientID: id})
	}
}

// Reserve before authentication so concurrent failures count. Successful logins
// release their slot. The process ceiling also bounds the number of map entries.
type loginLimiter struct {
	mu       sync.Mutex
	until    time.Time
	total    int
	accounts map[string]int
}

func (l *loginLimiter) reserve(name string, now time.Time) (func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.until) {
		l.until = now.Add(time.Minute)
		l.total = 0
		l.accounts = make(map[string]int)
	}
	if l.total >= 300 || (name != "" && l.accounts[name] >= 30) {
		return nil, false
	}
	l.total++
	l.accounts[name]++
	window := l.until
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.until == window {
			l.total--
			l.accounts[name]--
			if l.accounts[name] == 0 {
				delete(l.accounts, name)
			}
		}
	}, true
}

func (l *loginLimiter) login(c *gin.Context) {
	var input struct{ Name, Password, IDToken string }
	if c.ShouldBindJSON(&input) != nil {
		fail(c, 400)
		return
	}
	// Only trust the local login name when the password branch will run.
	key := ""
	if input.IDToken == "" || verifier == nil {
		key = digest(input.Name)
	}
	release, ok := l.reserve(key, time.Now())
	if !ok {
		fail(c, 429)
		return
	}
	var u User
	if input.IDToken != "" && verifier != nil {
		t, e := verifier.Verify(c.Request.Context(), input.IDToken)
		if e != nil || t.Subject == "" || db.Where("subject=? AND NOT disabled", t.Issuer+"#"+t.Subject).Take(&u).Error != nil {
			fail(c, 401)
			return
		}
	} else if db.Where("name=? AND NOT disabled", input.Name).Take(&u).Error != nil || bcrypt.CompareHashAndPassword([]byte(u.Hash), []byte(input.Password)) != nil {
		fail(c, 401)
		return
	}
	release()
	raw := rand.Text()
	must(db.Create(&Session{digest(raw), u.ID, time.Now().Add(8 * time.Hour)}).Error)
	c.JSON(200, M{"token": raw})
}
func admin(c *gin.Context) {
	if !who(c).Admin {
		fail(c, 403)
		return
	}
	c.Next()
}

var accountFormat = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
var regionFormat = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func iam(c *gin.Context) {
	var users []User
	var scopes []Scope
	var p Policy
	must(db.Find(&users).Error)
	must(db.Find(&scopes).Error)
	must(db.First(&p).Error)
	c.JSON(200, M{"users": users, "scopes": scopes, "policy": p, "actions": actions})
}
func mutate(c *gin.Context) {
	actor := who(c)
	err := db.Transaction(func(tx *gorm.DB) error {
		bad := errors.New("invalid input")
		switch c.FullPath() {
		case "/api/v1/iam/users":
			var x struct{ Name, Password, Subject string }
			if c.ShouldBindJSON(&x) != nil {
				return bad
			}
			var u User
			if x.Subject != "" {
				if strings.TrimSpace(x.Name) == "" {
					return bad
				}
				u = User{Name: x.Name, Subject: &x.Subject}
			} else {
				var e error
				u, e = newUser(x.Name, x.Password)
				if e != nil {
					return bad
				}
			}
			if e := tx.Create(&u).Error; e != nil {
				return e
			}
		case "/api/v1/iam/users/:id":
			var x struct{ Disabled *bool }
			if c.ShouldBindJSON(&x) != nil || x.Disabled == nil {
				return bad
			}
			var u User
			if tx.Where("id=? AND NOT admin", c.Param("id")).Take(&u).Error != nil {
				return bad
			}
			if err := tx.Model(&u).Update("disabled", *x.Disabled).Error; err != nil {
				return err
			}
			if err := tx.Where("uid=?", u.ID).Delete(&Session{}).Error; err != nil {
				return err
			}
		case "/api/v1/iam/scopes":
			var s Scope
			if c.ShouldBindJSON(&s) != nil || !accountFormat.MatchString(s.Account) || !regionFormat.MatchString(s.Region) || len(s.Name) > 320 || s.Provider != "baidu" && s.Provider != "volcengine" {
				return bad
			}
			s.ID = 0
			s.Demo = false
			if e := tx.Create(&s).Error; e != nil {
				return e
			}
		default:
			var x, prior Policy
			if c.ShouldBindJSON(&x) != nil || tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&prior).Error != nil || x.Version != prior.Version {
				return bad
			}
			for name, a := range x.Roles {
				if strings.TrimSpace(name) == "" || a == nil {
					return bad
				}
				for _, v := range a {
					if !slices.Contains(actions, v) {
						return bad
					}
				}
			}
			var users []string
			var ids []uint
			if tx.Model(&User{}).Pluck("name", &users).Error != nil || tx.Model(&Scope{}).Pluck("id", &ids).Error != nil {
				return bad
			}
			for name, members := range x.Groups {
				if strings.TrimSpace(name) == "" || members == nil {
					return bad
				}
				for _, u := range members {
					if !slices.Contains(users, u) {
						return bad
					}
				}
			}
			for _, g := range x.Grants {
				if (g.User == "") == (g.Group == "") || g.User != "" && !slices.Contains(users, g.User) || g.Group != "" && x.Groups[g.Group] == nil || !slices.Contains(ids, g.Scope) || x.Roles[g.Role] == nil {
					return bad
				}
			}
			x.ID = prior.ID
			x.Version++
			if err := tx.Save(&x).Error; err != nil {
				return err
			}
		}
		return tx.Create(&Audit{Actor: actor.Name, Action: c.FullPath()}).Error
	})
	if err != nil {
		fail(c, 409)
		return
	}
	c.Status(204)
}
