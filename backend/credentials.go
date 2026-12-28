package main

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"log"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// One encrypted credential per logical account, shared across its regions.
type CloudCredential struct {
	Provider  string `gorm:"primaryKey"`
	Account   string `gorm:"primaryKey"`
	Revision  string
	Products  string
	Sealed    []byte `json:"-"`
	UpdatedAt time.Time
}
type cloudKeys struct{ Access, Secret string }
type credentialInput struct {
	Scope
	cloudKeys
	Revision string
	Products []string
}

func keyCipher() (cipher.AEAD, error) {
	key, err := hex.DecodeString(os.Getenv("CMDB_CREDENTIAL_KEY"))
	if err != nil || len(key) != 32 || os.Getenv("CMDB_DEMO") != "0" {
		return nil, errors.New("credential management disabled")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(b)
}

func (v CloudCredential) context() []byte {
	return []byte("cmdb/1/" + v.Provider + "/" + v.Account + "/" + v.Revision + "/" + v.Products)
}
func (v CloudCredential) unlock(a cipher.AEAD) (cloudKeys, error) {
	var k cloudKeys
	if len(v.Sealed) < a.Overhead() {
		return k, errors.New("invalid credential")
	}
	b, e := a.Open(nil, nil, v.Sealed, v.context())
	if e != nil {
		return k, e
	}
	e = json.Unmarshal(b, &k)
	return k, e
}

func credentialsList(c *gin.Context) {
	var scopes []Scope
	var records []CloudCredential
	var homes []DNSHome
	must(db.Order("provider,account,region").Find(&scopes).Error)
	must(db.Select("provider", "account", "revision", "products", "updated_at").Find(&records).Error)
	must(db.Find(&homes).Error)
	_, e := keyCipher()
	c.JSON(200, M{"scopes": scopes, "records": records, "homes": homes, "enabled": e == nil, "demo": os.Getenv("CMDB_DEMO") == "1"})
}

var accessPattern = regexp.MustCompile("^[A-Za-z0-9_-]{6,128}$")
var secretPattern = regexp.MustCompile("^[!-~]{8,512}$")

func (in credentialInput) valid(action string) bool {
	if !accountFormat.MatchString(in.Account) || !regionFormat.MatchString(in.Region) || (in.Provider != "baidu" && in.Provider != "volcengine") || len(in.Name) > 320 || len(in.Products) > 5 {
		return false
	}
	for _, v := range in.Products {
		if !slices.Contains([]string{"rds", "redis", "dns", "vpn"}, v) && !(v == "postgres" && in.Provider == "volcengine") {
			return false
		}
	}
	if action == "remove" || action == "test" && in.Access == "" && in.Secret == "" {
		return in.Revision != ""
	}
	for _, v := range []string{in.Access, in.Secret} {
		if v == in.Account || v == strings.TrimSpace(in.Name) || v == in.Region {
			return false
		}
	}
	return (action == "save" || action == "test") && accessPattern.MatchString(in.Access) && secretPattern.MatchString(in.Secret)
}

func credentialAPI(c *gin.Context) {
	a, e := keyCipher()
	if e != nil {
		fail(c, 403)
		return
	}
	var in credentialInput
	action := c.Param("action")
	if c.ShouldBindJSON(&in) != nil || !in.valid(action) {
		fail(c, 400)
		return
	}
	in.ID = 0
	in.Demo = false
	in.Name = strings.TrimSpace(in.Name)
	audit := Audit{Actor: who(c).Name, Action: "credential." + action + " " + in.Provider + "/" + in.Account + "/" + in.Region}
	if action == "test" {
		k := in.cloudKeys
		if k.Access == "" {
			var v CloudCredential
			if db.Where("provider=? AND account=? AND revision=?", in.Provider, in.Account, in.Revision).Take(&v).Error != nil {
				fail(c, 409)
				return
			}
			k, e = v.unlock(a)
			if e != nil {
				fail(c, 409)
				return
			}
		}
		ok := probeCloud(collector.Worker{Provider: in.Provider, Region: in.Region, Access: k.Access, Secret: k.Secret})
		audit.Action += fmt.Sprintf(" ok=%t", ok)
		must(db.Create(&audit).Error)
		c.JSON(200, M{"ok": ok})
		return
	}
	e = db.Transaction(func(tx *gorm.DB) error {
		if err := in.change(tx, a, action == "remove"); err != nil {
			return err
		}
		return tx.Create(&audit).Error
	})
	if e != nil {
		fail(c, 409)
		return
	}
	c.Status(204)
}

func (in credentialInput) change(tx *gorm.DB, a cipher.AEAD, remove bool) error {
	conflict := errors.New("account conflict")
	s := in.Scope
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", s.Provider+"/"+s.Account).Error; err != nil {
		return err
	}
	var prior CloudCredential
	where := "provider=? AND account=?"
	if tx.Where(where, s.Provider, s.Account).Find(&prior).Error != nil || prior.Revision != in.Revision {
		return conflict
	}
	if prior.Revision != "" {
		if _, err := prior.unlock(a); err != nil {
			return err
		}
	}
	var scopes []Scope
	if tx.Where(where, s.Provider, s.Account).Order("id").Find(&scopes).Error != nil {
		return conflict
	}
	for _, row := range scopes {
		if row.Demo || lockScope(tx, row.ID) != nil {
			return conflict
		}
		if row.Region == s.Region {
			s.ID = row.ID
		}
		if err := expire(tx, row.ID, time.Now().UTC()); err != nil {
			return err
		}
		var n int64
		if remove && (tx.Model(&Plan{}).Where("scope=? AND minutes>0", row.ID).Count(&n).Error != nil || n > 0) {
			return conflict
		}
		if tx.Model(&Run{}).Where("scope=? AND status IN ('running','queued')", row.ID).Count(&n).Error != nil || n > 0 {
			return conflict
		}
	}
	if remove {
		if s.ID == 0 || prior.Revision == "" {
			return conflict
		}
		return tx.Delete(&prior).Error
	}
	if s.ID == 0 {
		if s.Name == "" || tx.Create(&s).Error != nil {
			return conflict
		}
	}
	if slices.Contains(in.Products, "dns") {
		var dns DNSHome
		if err := tx.Where(where, s.Provider, s.Account).Find(&dns).Error; err != nil {
			return err
		}
		if dns.Scope == 0 {
			if err := home(tx, s.ID); err != nil {
				return err
			}
		}
	}
	if err := bindAccount(tx, s, in.Access, prior.Revision != ""); err != nil {
		return err
	}
	v := CloudCredential{Provider: s.Provider, Account: s.Account, Revision: uuid.NewString(), Products: strings.Join(in.Products, ",")}
	b, _ := json.Marshal(in.cloudKeys)
	v.Sealed = a.Seal(nil, nil, b, v.context())
	return tx.Save(&v).Error
}

func probeCloud(w collector.Worker) bool {
	if w.Provider == "baidu" {
		r, e := w.Fetch("blist", M{"maxKeys": 1})
		_, ok := r["instances"].([]any)
		return e == nil && ok
	}
	r, e := w.Fetch("vlist", M{"MaxResults": 10})
	result, _ := r["Result"].(M)
	_, ok := result["Instances"].([]any)
	return e == nil && ok
}

func managedPoll() {
	a, e := keyCipher()
	must(e)
	for {
		managedPass(a, func(w collector.Worker) collector.Fetch { return w.Fetch })
		time.Sleep(5 * time.Second)
	}
}

func managedPass(a cipher.AEAD, fetch func(collector.Worker) collector.Fetch) {
	var scopes []Scope
	err := db.Raw(`SELECT s.* FROM scopes s JOIN cloud_credentials k USING(provider,account)
 WHERE NOT s.demo AND (EXISTS (SELECT 1 FROM runs r WHERE r.scope=s.id AND r.status='queued')
 OR EXISTS (SELECT 1 FROM plans p WHERE p.scope=s.id AND p.next<=now())) ORDER BY s.id`).Scan(&scopes).Error
	if err != nil {
		log.Print("managed queue unavailable")
		return
	}
	for _, s := range scopes {
		run, err := claimMode(db, s, time.Now().UTC(), true)
		if err != nil || run.Status != "running" {
			continue
		}
		var v CloudCredential
		err = db.Where("provider=? AND account=?", s.Provider, s.Account).Take(&v).Error
		k, unlockErr := v.unlock(a)
		if err != nil || unlockErr != nil || checkAccount(db, s, digest(k.Access)) != nil {
			db.Model(&run).Updates(M{"status": "failed", "error": "凭据不可用，请检查主密钥和账号绑定", "finished": time.Now().UTC()})
			continue
		}
		products := strings.Split(v.Products, ",")
		if slices.Contains(products, "dns") {
			var dns DNSHome
			if db.Where("provider=? AND account=?", s.Provider, s.Account).Take(&dns).Error != nil {
				db.Model(&run).Updates(M{"status": "failed", "error": "DNS 归属不可用", "finished": time.Now().UTC()})
				continue
			}
			if dns.Scope != s.ID {
				products = slices.DeleteFunc(products, func(p string) bool { return p == "dns" })
			}
		}
		w := collector.Worker{Provider: s.Provider, Region: s.Region, Access: k.Access, Secret: k.Secret}
		if _, err = executeProducts(db, s, fetch(w), run, strings.Join(products, ",")); err != nil {
			log.Printf("managed collection failed scope=%d", s.ID)
		}
	}
}
