package main

import (
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

var db *gorm.DB

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func fail(c *gin.Context, status int) {
	c.AbortWithStatusJSON(status, M{"error": http.StatusText(status)})
}
func routes() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	must(r.SetTrustedProxies(nil))
	r.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, _ any) { fail(c, 500) }), func(c *gin.Context) {
		c.Writer.Header().Set("Cache-Control", "no-store")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		c.Next()
	})
	v := r.Group("/api/v1")
	v.POST("/auth/login", new(loginLimiter).login)
	v.Use(auth)
	v.GET("/automation", autoView)
	v.POST("/security/plans/preview", func(c *gin.Context) { planSecurity(c, true) })
	v.POST("/security/plans", func(c *gin.Context) { planSecurity(c, false) })
	v.GET("/security/plans", securityPlans)
	v.POST("/security/plans/:id/stop", stopSecurityPlan)
	v.GET("/security/runs/:id", securityRunItems)
	v.POST("/security/scans", func(c *gin.Context) { submitAutomation(c, true, false) })
	v.POST("/security/schedules", func(c *gin.Context) { submitAutomation(c, true, true) })
	v.GET("/security/fixes", listFix)
	v.POST("/security/fixes", createFix)
	v.POST("/security/fixes/:id/confirm", confirmFix)
	v.POST("/security/fixes/:id/stop", stopFix)
	v.GET("/security/baselines", baselineList)
	v.GET("/security/summary", securitySummary)
	v.GET("/security/findings", securityFindings)
	v.GET("/security/sources", securitySources)
	v.POST("/security/sources", securitySources)
	v.GET("/security/hosts", securityHosts)
	v.GET("/security/hosts/:id/packages", securityPackages)
	v.GET("/automation/jobs", autoHistory)
	v.POST("/automation/jobs", autoSubmit)
	v.GET("/automation/jobs/:batch/log", autoLog)
	v.GET("/automation/output/:id", autoOutput)
	v.GET("/automation/schedules", autoSchedules)
	v.POST("/automation/schedules/:id/stop", stopSchedule)
	v.GET("/automation/alerts", autoAlerts)
	v.POST("/automation/alerts/read", readAlerts)
	v.GET("/cost/optimization", optimization)
	v.POST("/cost/decision", decision)
	v.POST("/cost/verify", verifySaving)
	v.GET("/cost/decision/:id", decisionLog)
	v.GET("/cost/budgets", budgets)
	v.PUT("/cost/budgets", setBudget)
	v.GET("/cost/metrics/:id", metricDetail)
	v.POST("/cost/monitor", monitorControl)
	v.GET("/cost", costReport)
	v.POST("/cost/sync", costSync)
	v.POST("/auth/logout", func(c *gin.Context) {
		must(db.Delete(&Session{}, "id=?", digest(strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer "))).Error)
		c.Status(204)
	})
	v.GET("/me/permissions", func(c *gin.Context) {
		u := who(c)
		var scopes []Scope
		must(db.Where("id IN ?", u.scopes("asset.read")).Order("id").Find(&scopes).Error)
		c.JSON(200, M{"name": u.Name, "admin": u.Admin, "scopes": scopes, "permissions": u.Perm})
	})
	v.GET("/resources", list)
	v.GET("/scopes/:id/atlas", atlas)
	v.GET("/scopes/:id/history", timeline)
	v.GET("/resources/:id/assignment", assignment)
	v.PUT("/resources/:id/assignment", assignment)
	v.GET("/resources/:id/impact", impact)
	v.GET("/resources/:id/paths", pathPage)
	v.GET("/schedules", plans)
	v.PUT("/scopes/:id/schedule", syncRequest)
	v.POST("/scopes/:id/sync", syncRequest)
	for _, suffix := range []string{"", "/relations", "/changes"} {
		v.GET("/resources/:id"+suffix, detail)
	}
	v.GET("/runs", func(c *gin.Context) {
		var rows []Run
		q := db.Where("scope IN ?", who(c).scopes("coverage.read")).Order("id DESC")
		if day := c.Query("day"); day != "" {
			start, err := time.ParseInLocation("2006-01-02", day, chinaTime)
			if err != nil {
				fail(c, 400)
				return
			}
			q = q.Omit("Counts").Where("trigger=? AND started>=? AND started<?", "scheduled", start, start.AddDate(0, 0, 1))
		} else if batch := c.Query("batch"); batch != "" {
			id, err := strconv.ParseUint(batch, 10, 63)
			if err != nil || id == 0 {
				fail(c, 400)
				return
			}
			q = q.Where("id=?", id)
		} else {
			q = q.Where("status IN ('queued','running') OR id IN (SELECT id FROM (" + rankedRuns + ") ranked WHERE pos<=2)")
		}
		must(q.Find(&rows).Error)
		for i, r := range rows {
			rows[i].Status = r.displayStatus()
			if !slices.Contains(who(c).Perm[r.Scope], "asset.evidence.read") {
				for _, stats := range r.Counts {
					delete(stats, "url")
				}
			}
		}
		c.JSON(200, M{"items": rows})
	})
	v.POST("/scopes/:id/replay", func(c *gin.Context) {
		u := who(c)
		var s Scope
		if os.Getenv("CMDB_DEMO") != "1" || db.Where("id IN ? AND id=? AND demo", u.scopes("cloud.sync.run"), c.Param("id")).Take(&s).Error != nil {
			fail(c, 404)
			return
		}
		run, e := syncScope(db, s, collector.Replay(s.Provider), u.Name)
		if e != nil {
			fail(c, 409)
			return
		}
		c.JSON(200, M{"batch": run.ID})
	})
	a := v.Group("/iam", admin)
	a.GET("", iam)
	a.GET("/credentials", credentialsList)
	a.GET("/gitlab", gitLabView)
	a.POST("/gitlab/:action", gitLabUpdate)
	a.POST("/credentials/:action", credentialAPI)
	a.POST("/users", mutate)
	a.PATCH("/users/:id", mutate)
	a.PUT("/policy", mutate)
	a.POST("/scopes", mutate)
	a.GET("/audit", func(c *gin.Context) {
		var logs []Audit
		must(db.Order("id DESC").Limit(100).Find(&logs).Error)
		c.JSON(200, logs)
	})
	return r
}
func list(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	scope, e := strconv.ParseUint(c.DefaultQuery("scope", "0"), 10, 32)
	if page < 1 || page > 1000000 || limit < 1 || limit > 100 || e != nil {
		fail(c, 400)
		return
	}
	tx := db.WithContext(c.Request.Context())
	q := tx.Model(&Resource{}).Where("scope IN ?", who(c).scopes("asset.read"))
	provider, account := c.Query("provider"), c.Query("account")
	if account != "" || provider != "" {
		if account == "" || provider != "baidu" && provider != "volcengine" {
			fail(c, 400)
			return
		}
		q = q.Where("scope IN (?)", db.Model(&Scope{}).Select("id").Where("provider=? AND account=?", provider, account))
	}
	if scope != 0 {
		q = q.Where("scope=?", scope)
	}
	if mode := c.Query("options"); mode == "1" || mode == "products" {
		var products, tags []string
		must(q.Session(&gorm.Session{}).Distinct("product").Order("product").Pluck("product", &products).Error)
		if mode == "products" {
			c.JSON(200, M{"products": products})
			return
		}
		sub := q.Session(&gorm.Session{}).Select("fields").Where(freshTags + " and jsonb_typeof(fields->'tags')='object'")
		must(tx.Raw("select distinct t.key||'='||t.value as tag from (?) r cross join lateral jsonb_each_text(r.fields->'tags') t order by tag limit 300", sub).Scan(&tags).Error)
		c.JSON(200, M{"products": products, "tags": tags})
		return
	}
	if product := c.Query("product"); product != "" {
		q = q.Where("product=?", product)
	}
	if t := strings.TrimSpace(c.Query("q")); t != "" {
		q = q.Where("strpos(lower(id || ' ' || native || ' ' || name || ' ' || product || ' ' || coalesce((case when "+freshTags+" then fields else fields-'tags' end)::text,'')),lower(?))>0 OR id IN (SELECT resource FROM assignments WHERE strpos(lower(service || ' ' || team || ' ' || owner),lower(?))>0)", t, t)
	}
	if k, v, ok := strings.Cut(c.Query("tag"), "="); ok && k != "" {
		q = q.Where(freshTags+" AND jsonb_extract_path_text(fields,'tags',?)=?", k, v)
	} else if c.Query("tag") != "" {
		fail(c, 400)
		return
	}
	var counts []struct {
		Kind  string `json:"kind"`
		Scope uint   `json:"scope_id"`
		N     int    `json:"n"`
	}
	must(q.Session(&gorm.Session{}).Select("kind,scope,count(*) n").Group("kind,scope").Scan(&counts).Error)
	if k := c.Query("kind"); k != "" {
		q = q.Where("kind=?", k)
	}
	rows := []Resource{}
	if c.Query("view") == "ledger" {
		// The table needs only these summary fields, not provider payloads.
		q = q.Select(`id,scope,kind,native,name,product,missing,paused,batch,
			jsonb_strip_nulls(jsonb_build_object(
				'tags',fields->'tags','private_ip',fields->'private_ip','address',fields->'address',
				'cidr',fields->'cidr','vcpus',fields->'vcpus','memory',fields->'memory',
				'state',fields->'state','phase',fields->'phase'
			)) AS fields,
			CASE WHEN jsonb_exists(sources,'tags') THEN jsonb_build_object('tags',sources->'tags') END AS sources`)
	} else {
		q = q.Omit("Unresolved", "Summary", "Paths", "PathCounts")
	}
	must(q.Order("kind,name,id").Limit(limit).Offset((page - 1) * limit).Find(&rows).Error)
	for i := range rows {
		markFields(&rows[i])
		rows[i].Sources = nil
	}
	c.JSON(200, M{"items": rows, "counts": counts})
}
func detail(c *gin.Context) {
	path := c.FullPath()
	action := "asset.read"
	if strings.HasSuffix(path, "/relations") {
		action = "relation.read"
	} else if strings.HasSuffix(path, "/changes") {
		action = "asset.history.read"
	}
	tx := db.WithContext(c.Request.Context())
	var a Resource
	u := who(c)
	query := tx.Model(&Resource{})
	includePaths := action == "relation.read" && c.Query("include_path_profiles") == "1"
	fieldsOnly := action == "asset.read" && c.Query("view") == "fields"
	if fieldsOnly {
		query = query.Omit("Unresolved", "Summary", "Paths", "PathCounts")
	} else if includePaths {
		query = query.Select("id,kind,scope,batch,paths,path_counts,missing")
	} else if action == "relation.read" || action == "asset.history.read" {
		query = query.Select("id,scope,batch")
	}
	if query.Where("scope IN ? AND id=?", u.scopes(action), c.Param("id")).Take(&a).Error != nil {
		fail(c, 404)
		return
	}
	grants := u.Perm[a.Scope]
	switch action {
	case "asset.history.read":
		var changes []Change
		query := tx.Where("resource=?", a.ID)
		if !slices.Contains(grants, "relation.read") {
			query = query.Where("NOT jsonb_exists(diff,'target')")
		}
		must(query.Order("id DESC").Limit(50).Find(&changes).Error)
		c.JSON(200, M{"items": changes})
	case "relation.read":
		offset, e := strconv.Atoi(c.DefaultQuery("offset", "0"))
		if e != nil || offset < 0 || offset > 1000000 {
			fail(c, 400)
			return
		}
		var rows []struct {
			ID       string `json:"id"`
			Kind     string `json:"kind"`
			Name     string `json:"name"`
			Native   string `json:"native_id"`
			Relation string `json:"relation"`
			Outgoing bool   `json:"out"`
			Evidence
			Scope uint `json:"scope"`
		}
		must(tx.Raw(`SELECT r.id,r.kind,r.name,r.native,r.scope,e.relation,e.basis,e.api,e.field_path,e.src=? AS outgoing FROM edges e JOIN resources r ON r.scope=e.scope AND r.batch=? AND r.id=CASE WHEN e.src=? THEN e.dst ELSE e.src END WHERE e.scope=? AND (e.src=? OR e.dst=?) ORDER BY e.relation,r.id,e.src LIMIT 101 OFFSET ?`, a.ID, a.Batch, a.ID, a.Scope, a.ID, a.ID, offset).Scan(&rows).Error)
		var paths []Path
		if includePaths && (a.PathCounts != nil || a.Missing != 0) {
			paths = a.Paths
		}
		result := M{"batch": a.Batch, "more": len(rows) > 100}
		if includePaths && a.Kind == "compute.instance" && slices.Contains(grants, "coverage.read") {
			// Only disclose product coverage for this authorized scope and batch.
			// No collector errors, account details or fields from other runs.
			var run Run
			must(tx.Select("results").Where("scope=? AND id=?", a.Scope, a.Batch).Find(&run).Error)
			if len(run.Results) > 0 {
				result["network_gaps"] = networkGaps(run.Results)
			}
		}
		page := rows[:min(len(rows), 100)]
		ids := []string{}
		for i := range page {
			if !slices.Contains(grants, "asset.evidence.read") {
				page[i].redact()
			}
			ids = append(ids, page[i].ID)
		}
		result["items"] = page
		if len(rows) == 0 {
			result["items"] = []M{}
		}
		if len(paths)+len(ids) > 0 {
			result["profiles"] = profiles(tx, a, paths, ids)
		}
		c.JSON(200, result)
	default:
		markFields(&a)
		if !slices.Contains(grants, "asset.evidence.read") {
			a.Sources = nil
		}
		if fieldsOnly {
			c.JSON(200, a)
			return
		}
		if !slices.Contains(grants, "relation.read") {
			a.Unresolved = nil
			a.Summary = nil
			a.Paths = nil
			a.PathCounts = nil
		} else if a.PathCounts == nil && a.Missing == 0 {
			// Upgrading the schema does not re-evaluate old forwarding decisions.
			a.GraphPending = true
			a.Paths, a.Summary = nil, nil
		} else if c.Query("view") != "overview" {
			a.Profiles = profiles(tx, a, a.Paths, nil)
		}
		c.JSON(200, a)
	}
}
func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL required")
	}
	var err error
	db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		log.Fatal("database unavailable")
	}
	sql, e := db.DB()
	must(e)
	sql.SetMaxOpenConns(20)
	sql.SetMaxIdleConns(10)
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "automation-worker":
			runAutomation()
		case "managed-worker":
			managedPoll()
		case "history-maintenance", "security-maintenance":
			if len(os.Args) < 3 || len(os.Args) > 4 || len(os.Args) == 4 && os.Args[3] != "--apply" {
				log.Fatal(os.Args[1] + " DAYS [--apply]")
			}
			days, err := strconv.Atoi(os.Args[2])
			must(err)
			maintain := maintainHistory
			if os.Args[1] == "security-maintenance" {
				maintain = maintainSecurity
			}
			result, err := maintain(db, days, len(os.Args) == 4)
			must(err)
			log.Print(encoded(result))
		case "init":
			if err := checkExternalDB(db); err != nil {
				log.Fatal(err)
			}
			must(bootstrap(db))
		case "collect", "worker", "rotate-key":
			if len(os.Args) != 3 {
				log.Fatal("collect|worker|rotate-key scope_id")
			}
			s, fetch, err := liveWorker(db, os.Args[2], os.Args[1] == "rotate-key")
			must(err)
			if os.Args[1] == "worker" {
				poll([]Scope{s}, fetch)
			} else if os.Args[1] == "collect" {
				_, err = syncScope(db, s, fetch(s), "worker")
				must(err)
			}
		default:
			log.Fatal("unknown command")
		}
		return
	}
	configure()
	go patchSigner()
	if os.Getenv("CMDB_DEMO") == "1" {
		var scopes []Scope
		must(db.Where("demo").Find(&scopes).Error)
		go costWorker(nil, true)
		go monitorWorker(nil, true)
		go poll(scopes, func(s Scope) collector.Fetch { return collector.Replay(s.Provider) })
	}
	addr := os.Getenv("CMDB_ADDR")
	if addr == "" {
		addr = "127.0.0.1:9361"
	}
	server := http.Server{Addr: addr, Handler: routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second}
	log.Fatal(server.ListenAndServe())
}
