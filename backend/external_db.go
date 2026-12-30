package main

import (
	"errors"
	"os"

	"gorm.io/gorm"
)

// Run before migrations, including upgrades and restores. A different project
// name or application port does not isolate an external database.
func checkExternalDB(db *gorm.DB) error {
	if os.Getenv("CMDB_EXTERNAL_PG") != "1" {
		return nil
	}
	var state struct {
		Writable    bool
		Empty       bool
		Existing    bool
		Credentials bool
		GitLab      bool
	}
	if err := db.Raw(`SELECT NOT pg_is_in_recovery()
 AND current_setting('transaction_read_only')='off'
 AND has_schema_privilege(current_user,'public','USAGE')
 AND has_schema_privilege(current_user,'public','CREATE')
 AND current_schema()='public' AS writable,
 NOT EXISTS (SELECT FROM pg_tables WHERE schemaname='public') AS empty,
 to_regclass('public.scopes') IS NOT NULL AND to_regclass('public.users') IS NOT NULL
 AND to_regclass('public.policies') IS NOT NULL AS existing,
 to_regclass('public.cloud_credentials') IS NOT NULL AS credentials,
 to_regclass('public.gitlab_sources') IS NOT NULL AS git_lab`).Scan(&state).Error; err != nil || !state.Writable {
		return errors.New("需要 PostgreSQL 可写主库和 public schema 的 USAGE、CREATE 权限")
	}
	if !state.Empty && !state.Existing {
		return errors.New("目标 public schema 非空且无法识别为 CMDB，请使用独立空库")
	}
	if state.Existing {
		var demos int64
		if db.Model(&Scope{}).Where("demo").Count(&demos).Error != nil || demos != 0 {
			return errors.New("无法确认正式库或包含演示账号，已停止迁移")
		}
	}
	key, err := keyCipher()
	if err != nil {
		return err
	}
	if state.GitLab {
		var row GitLabSource
		if err := db.Where("id=1").Find(&row).Error; err != nil {
			return errors.New("无法检查 GitLab 配置")
		}
		if row.ID != 0 {
			if _, err := row.token(key); err != nil {
				return errors.New("GitLab 凭据主密钥不匹配，请恢复原 CMDB_CREDENTIAL_KEY")
			}
		}
	}
	if state.Credentials {
		var rows []CloudCredential
		if err := db.Find(&rows).Error; err != nil {
			return errors.New("无法检查已有托管凭据")
		}
		for _, row := range rows {
			if _, err := row.unlock(key); err != nil {
				return errors.New("凭据主密钥不匹配，请恢复原 CMDB_CREDENTIAL_KEY")
			}
		}
	}
	return nil
}
