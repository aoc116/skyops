package batch15

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/gorm"
)

type ImportInsert struct {
	UserID       int64
	Code         string
	Asset        ImportAsset
	GroupID      *int64
	CredentialID *int64
}

// AssetCreator uses the existing asset model/validator and binding operation
// on the supplied transaction. It must not open an independent transaction.
type AssetCreator func(context.Context, *gorm.DB, ImportInsert) (int64, error)

type ImportService struct {
	db     *gorm.DB
	create AssetCreator
	audit  AuditWriter
}

func NewImportService(db *gorm.DB, create AssetCreator, audit AuditWriter) *ImportService {
	return &ImportService{db: db, create: create, audit: audit}
}

type groupRef struct {
	ID   int64
	Name string
}
type credentialRef struct {
	ID             int64
	Name           string
	Status         int
	AssetID        *int64
	CredentialType string
}
type importRefs struct {
	groups      map[string]int64
	credentials map[string][]credentialRef
	existing    map[string]bool
}

func setStrings(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
func setInts(set map[int]bool) []int {
	out := make([]int, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Ints(out)
	return out
}

func loadImportRefs(tx *gorm.DB, rows []ImportRow) (importRefs, error) {
	refs := importRefs{groups: map[string]int64{}, credentials: map[string][]credentialRef{}, existing: map[string]bool{}}
	hosts, groups, creds := map[string]bool{}, map[string]bool{}, map[string]bool{}
	ports := map[int]bool{}
	for _, r := range rows {
		if r.Status != "valid" {
			continue
		}
		hosts[r.Host] = true
		ports[r.Port] = true
		if r.GroupName != "" {
			groups[r.GroupName] = true
		}
		if r.CredentialName != "" {
			creds[r.CredentialName] = true
		}
	}
	if len(hosts) > 0 {
		var found []struct {
			Host string
			Port int
		}
		if err := tx.Raw(`SELECT batch15_normalize_host(host) AS host,port
			FROM assets WHERE deleted_at IS NULL
			AND batch15_normalize_host(host) IN ? AND port IN ?`, setStrings(hosts), setInts(ports)).Scan(&found).Error; err != nil {
			return refs, err
		}
		for _, r := range found {
			host, err := normalizedHost(r.Host)
			if err == nil {
				refs.existing[endpointKey(host, r.Port)] = true
			}
		}
	}
	if len(groups) > 0 {
		var found []groupRef
		if err := tx.Raw("SELECT id,name FROM asset_groups WHERE name IN ?", setStrings(groups)).Scan(&found).Error; err != nil {
			return refs, err
		}
		for _, g := range found {
			refs.groups[g.Name] = g.ID
		}
	}
	if len(creds) > 0 {
		var found []credentialRef
		if err := tx.Raw(`SELECT c.id,c.name,c.status,c.asset_id,c.credential_type::text AS credential_type FROM credentials c
			WHERE c.name IN ? AND (to_jsonb(c)->>'deleted_at') IS NULL`, setStrings(creds)).Scan(&found).Error; err != nil {
			return refs, err
		}
		for _, c := range found {
			refs.credentials[c.Name] = append(refs.credentials[c.Name], c)
		}
	}
	return refs, nil
}

// Only recognized credentials may be bound automatically. Keep this list
// aligned with the existing provider credential enumerations.
func compatibleCredential(assetType, credentialType string) bool {
	kind := strings.ToLower(strings.TrimSpace(credentialType))
	switch assetType {
	case "server":
		return kind == "ssh_password" || kind == "ssh_private_key" || kind == "ssh_key"
	case "rdp_server":
		return kind == "rdp_password" || kind == "windows_password"
	default:
		return false
	}
}

func planRows(rows []ImportRow, refs importRefs, createGroups bool) {
	seen := map[string]bool{}
	reserved := map[int64]bool{}
	for i := range rows {
		row := &rows[i]
		if row.Status != "valid" {
			continue
		}
		key := endpointKey(row.Host, row.Port)
		if refs.existing[key] || seen[key] {
			row.Status = "duplicate"
			row.Reason = "已有同 host:port 资产，或本次导入内重复"
			continue
		}
		if row.GroupName != "" {
			if refs.groups[row.GroupName] > 0 {
				row.GroupAction = "existing"
			} else if createGroups {
				row.GroupAction = "create"
			} else {
				row.Status = "invalid"
				row.Reason = "分组不存在，且未启用自动建组"
				continue
			}
		}
		if row.CredentialName != "" {
			list := refs.credentials[row.CredentialName]
			switch {
			case len(list) == 0:
				row.Status = "invalid"
				row.Reason = "未找到匹配凭证"
			case len(list) != 1:
				row.Status = "invalid"
				row.Reason = "凭证名称不唯一，请先消除歧义"
			case !compatibleCredential(row.Type, list[0].CredentialType):
				row.Status = "invalid"
				row.Reason = "凭证类型与服务器协议不匹配"
			case list[0].Status != 1:
				row.Status = "invalid"
				row.Reason = "凭证已禁用"
			case list[0].AssetID != nil || reserved[list[0].ID]:
				row.Status = "invalid"
				row.Reason = "凭证已绑定资产或已被本次其他行选择"
			default:
				reserved[list[0].ID] = true
			}
			if row.Status != "valid" {
				continue
			}
		}
		seen[key] = true
		row.Reason = "可以导入"
	}
}

func randomID(size int) (string, error) {
	bytes := make([]byte, size)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

func (s *ImportService) Run(ctx context.Context, actor security.AuditRecord, req ImportRequest, canUseCredentials bool) (ImportResponse, error) {
	if s == nil || s.db == nil || actor.UserID == nil || *actor.UserID <= 0 {
		return ImportResponse{}, ErrForbidden
	}
	rows, err := ParseImport(req.Text)
	if err != nil {
		return ImportResponse{}, err
	}
	for _, row := range rows {
		if row.Status == "valid" && row.CredentialName != "" && !canUseCredentials {
			return ImportResponse{}, ErrForbidden
		}
	}
	out := ImportResponse{DryRun: req.DryRun, Rows: rows, Total: len(rows)}
	if req.DryRun {
		err := quiet(s.db, ctx).Transaction(func(tx *gorm.DB) error {
			if err := limitTransaction(tx); err != nil {
				return err
			}
			refs, err := loadImportRefs(tx, rows)
			if err != nil {
				return err
			}
			planRows(rows, refs, req.AutoCreateGroups)
			summarizePreview(&out)
			return nil
		}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
		if err != nil {
			return ImportResponse{}, err
		}
		return out, nil
	}
	if s.create == nil || s.audit == nil {
		return ImportResponse{}, ErrInvalid
	}
	batchID, err := randomID(16)
	if err != nil {
		return ImportResponse{}, err
	}
	out.BatchID = batchID
	start := time.Now()
	err = quiet(s.db, ctx).Transaction(func(tx *gorm.DB) error {
		if err := limitTransaction(tx); err != nil {
			return err
		}
		// Serialize batch imports with one another and with existing asset
		// CRUD writers, which may not yet participate in endpoint-key locks.
		// SELECT/read-only Dashboard queries remain available.
		if err := tx.Exec("LOCK TABLE assets IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
			return ErrConflict
		}
		refs, err := loadImportRefs(tx, rows)
		if err != nil {
			return err
		}
		planRows(rows, refs, req.AutoCreateGroups)
		summarizePreview(&out)
		for i := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			row := &rows[i]
			if row.Status == "duplicate" {
				if req.SkipDuplicates {
					row.Status = "skipped"
					out.Skipped++
				} else {
					row.Status = "failed"
					out.Failed++
				}
				continue
			}
			if row.Status != "valid" {
				out.Failed++
				continue
			}
			// A failed row must not leave behind a new empty group, credential
			// binding, or a partially created asset.
			point := fmt.Sprintf("batch15_row_%d", i)
			if err := tx.Exec("SAVEPOINT " + point).Error; err != nil {
				return err
			}
			assetID, groupID, groupAction, rowErr := s.insertRow(ctx, tx, *actor.UserID, *row, refs, req.AutoCreateGroups)
			if rowErr != nil {
				if err := tx.Exec("ROLLBACK TO SAVEPOINT " + point).Error; err != nil {
					return err
				}
				if err := tx.Exec("RELEASE SAVEPOINT " + point).Error; err != nil {
					return err
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				row.Status = "failed"
				row.Reason = "入库失败或引用已变化，请重新预检"
				out.Failed++
				continue
			}
			if err := tx.Exec("RELEASE SAVEPOINT " + point).Error; err != nil {
				return err
			}
			if groupID != nil && row.GroupName != "" {
				refs.groups[row.GroupName] = *groupID
			}
			row.AssetID = &assetID
			row.GroupAction = groupAction
			row.Status = "created"
			row.Reason = "导入成功"
			out.Success++
		}
		// One transactional audit record per confirmed batch, never log raw
		// CSV, credentials, remote receipts or per-row input.
		return s.audit(ctx, tx, auditRecord(actor, "assets.batch_import", "asset_batch", batchID, start))
	})
	if err != nil {
		return ImportResponse{}, err
	}
	return out, nil
}

func summarizePreview(out *ImportResponse) {
	for _, row := range out.Rows {
		switch row.Status {
		case "valid":
			out.Valid++
		case "duplicate":
			out.Duplicate++
		default:
			out.Invalid++
		}
	}
}

func (s *ImportService) insertRow(ctx context.Context, tx *gorm.DB, userID int64, row ImportRow, refs importRefs, createGroups bool) (int64, *int64, string, error) {
	var groupID, credentialID *int64
	groupAction := ""
	if row.GroupName != "" {
		var id int64
		if refs.groups[row.GroupName] > 0 {
			res := tx.Raw("SELECT id FROM asset_groups WHERE id=? AND name=? FOR KEY SHARE", refs.groups[row.GroupName], row.GroupName).Scan(&id)
			if res.Error != nil || res.RowsAffected != 1 {
				return 0, nil, "", ErrConflict
			}
			groupAction = "existing"
		} else {
			if !createGroups {
				return 0, nil, "", ErrConflict
			}
			res := tx.Raw(`INSERT INTO asset_groups(name,description,color,sort_order,created_at,updated_at)
				VALUES(?, '', '#3478f6',0,now(),now()) ON CONFLICT(name) DO NOTHING RETURNING id`, row.GroupName).Scan(&id)
			if res.Error != nil {
				return 0, nil, "", res.Error
			}
			if res.RowsAffected == 1 {
				groupAction = "created"
			} else {
				res = tx.Raw("SELECT id FROM asset_groups WHERE name=? FOR KEY SHARE", row.GroupName).Scan(&id)
				if res.Error != nil || res.RowsAffected != 1 {
					return 0, nil, "", ErrConflict
				}
				groupAction = "existing"
			}
		}
		if id <= 0 {
			return 0, nil, "", ErrConflict
		}
		groupID = &id
	}
	if row.CredentialName != "" {
		list := refs.credentials[row.CredentialName]
		if len(list) != 1 {
			return 0, nil, "", ErrConflict
		}
		var current credentialRef
		res := tx.Raw(`SELECT c.id,c.name,c.status,c.asset_id,c.credential_type::text AS credential_type FROM credentials c
			WHERE c.id=? AND (to_jsonb(c)->>'deleted_at') IS NULL FOR UPDATE`, list[0].ID).Scan(&current)
		if res.Error != nil || res.RowsAffected != 1 || current.Name != row.CredentialName ||
			current.Status != 1 || current.AssetID != nil || !compatibleCredential(row.Type, current.CredentialType) {
			return 0, nil, "", ErrConflict
		}
		credentialID = &current.ID
	}
	code, err := randomID(16)
	if err != nil {
		return 0, nil, "", err
	}
	id, err := s.create(ctx, tx, ImportInsert{UserID: userID, Code: "import-" + code, Asset: row.ImportAsset,
		GroupID: groupID, CredentialID: credentialID})
	if err != nil {
		return 0, nil, "", err
	}
	if id <= 0 {
		return 0, nil, "", ErrConflict
	}
	return id, groupID, groupAction, nil
}
