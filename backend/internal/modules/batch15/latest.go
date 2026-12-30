package batch15

import (
	"context"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

const MaxBatchAssets = 500

type LatestJob struct {
	ID               int64     `json:"id"`
	Status           string    `json:"status"`
	TargetPort       *int      `json:"target_port"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	Synced           *bool     `json:"synced"`
	AssetSynced      *bool     `json:"asset_synced"`
	CredentialSynced *bool     `json:"credential_synced"`
}

type LatestItem struct {
	AssetID int64      `json:"asset_id"`
	Latest  *LatestJob `json:"latest"`
}

type LatestResponse struct {
	Items []LatestItem `json:"items"`
}

type AllowedAssets func(context.Context, int64, []int64) ([]int64, error)

func uniqueIDs(ids []int64) ([]int64, error) {
	if len(ids) == 0 || len(ids) > MaxBatchAssets {
		return nil, ErrInvalid
	}
	out := make([]int64, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 {
			return nil, ErrInvalid
		}
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out, nil
}

func parseBool(s string) *bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "t", "1", "yes":
		v := true
		return &v
	case "false", "f", "0", "no":
		v := false
		return &v
	default:
		return nil
	}
}

func parsePort(s string) *int {
	v, err := strconv.Atoi(s)
	if err != nil || v < 1 || v > 65535 {
		return nil
	}
	return &v
}

// LatestJobs executes exactly one DISTINCT ON query for all authorized IDs.
// No ciphertext, confirmation tokens, scripts or step-log bodies are selected.
func LatestJobs(ctx context.Context, db *gorm.DB, userID int64, ids []int64, authorize AllowedAssets) (LatestResponse, error) {
	ids, err := uniqueIDs(ids)
	if err != nil {
		return LatestResponse{}, err
	}
	if userID <= 0 || db == nil || authorize == nil {
		return LatestResponse{}, ErrForbidden
	}
	allowed, err := authorize(ctx, userID, ids)
	if err != nil {
		return LatestResponse{}, err
	}
	allowedSet := make(map[int64]bool, len(allowed))
	for _, id := range allowed {
		allowedSet[id] = true
	}
	for _, id := range ids {
		if !allowedSet[id] {
			return LatestResponse{}, ErrForbidden
		}
	}
	var rows []struct {
		AssetID          int64
		ID               *int64
		Status           string
		TargetPort       string
		CreatedAt        *time.Time
		UpdatedAt        *time.Time
		Synced           string
		AssetSynced      string
		CredentialSynced string
	}
	result := quiet(db, ctx).Raw(`WITH latest AS (
		SELECT DISTINCT ON (j.asset_id) j.asset_id,j.id,j.status::text AS status,
			COALESCE(to_jsonb(j)->>'target_port','') AS target_port,
			j.created_at,j.updated_at,
			COALESCE(to_jsonb(j)->>'synced',to_jsonb(j)->>'sync_completed',
				to_jsonb(j)->>'synced_back',to_jsonb(j)->>'sync_success','') AS synced,
			COALESCE(to_jsonb(j)->>'asset_synced',to_jsonb(j)->>'synced_to_asset',
				to_jsonb(j)->>'asset_port_synced','') AS asset_synced,
			COALESCE(to_jsonb(j)->>'credential_synced',to_jsonb(j)->>'credentials_synced',
				to_jsonb(j)->>'synced_to_credentials',to_jsonb(j)->>'credential_password_synced','') AS credential_synced
		FROM hardening_jobs j WHERE j.asset_id IN ?
		  AND (to_jsonb(j)->>'deleted_at') IS NULL
		ORDER BY j.asset_id,j.created_at DESC,j.id DESC
	)
	SELECT a.id AS asset_id,l.id,COALESCE(l.status,'') AS status,
		COALESCE(l.target_port,'') AS target_port,l.created_at,l.updated_at,
		COALESCE(l.synced,'') AS synced,COALESCE(l.asset_synced,'') AS asset_synced,
		COALESCE(l.credential_synced,'') AS credential_synced
	FROM assets a LEFT JOIN latest l ON l.asset_id=a.id
	WHERE a.id IN ? AND a.deleted_at IS NULL`, ids, ids).Scan(&rows)
	if result.Error != nil {
		return LatestResponse{}, result.Error
	}
	if len(rows) != len(ids) {
		return LatestResponse{}, ErrConflict
	}
	byID := make(map[int64]*LatestJob, len(rows))
	for _, r := range rows {
		if r.ID == nil {
			byID[r.AssetID] = nil
			continue
		}
		if r.CreatedAt == nil || r.UpdatedAt == nil {
			return LatestResponse{}, ErrConflict
		}
		synced, assetSynced, credentialSynced := parseBool(r.Synced), parseBool(r.AssetSynced), parseBool(r.CredentialSynced)
		if synced == nil && assetSynced != nil && credentialSynced != nil {
			v := *assetSynced && *credentialSynced
			synced = &v
		}
		byID[r.AssetID] = &LatestJob{ID: *r.ID, Status: r.Status, TargetPort: parsePort(r.TargetPort),
			CreatedAt: *r.CreatedAt, UpdatedAt: *r.UpdatedAt, Synced: synced,
			AssetSynced: assetSynced, CredentialSynced: credentialSynced}
	}
	out := LatestResponse{Items: make([]LatestItem, 0, len(ids))}
	for _, id := range ids {
		out.Items = append(out.Items, LatestItem{AssetID: id, Latest: byID[id]})
	}
	return out, nil
}
