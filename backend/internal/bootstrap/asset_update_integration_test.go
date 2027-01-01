package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
)

func TestAssetUpdateEmptyTagsAndMetadata(t *testing.T) {
	server, api, _ := newSmokeSession(t)
	db := server.db
	repo := repository.NewAssetRepository(db)
	ctx := context.Background()
	group := objectID(t, api.request(http.MethodPost, "/api/v1/asset-groups", map[string]any{
		"name": "UpdateGroup", "color": "#409eff",
	}))
	body := map[string]any{
		"code": "batch18", "name": "Update test", "host": "192.0.2.18",
		"type": "server", "port": 22, "provider": "ssh", "description": "old",
		"group_id": group, "metadata": map[string]any{"os": "old"}, "tags": []string{"old"},
	}
	id := objectID(t, api.request(http.MethodPost, "/api/v1/assets", body))
	path := fmt.Sprintf("/api/v1/assets/%d", id)

	// Normalize() in GetByID can mask NULLs. Check the underlying JSONB too.
	check := func(tags []string, meta map[string]any, groupID *int64) {
		t.Helper()
		wantTags, err := json.Marshal(tags)
		if err != nil {
			t.Fatal(err)
		}
		wantMeta, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		var ok bool
		err = db.Raw(`SELECT (tags IS NOT NULL AND metadata IS NOT NULL
            AND jsonb_typeof(tags)='array' AND jsonb_typeof(metadata)='object'
            AND tags = CAST(? AS jsonb) AND metadata = CAST(? AS jsonb)
            AND group_id IS NOT DISTINCT FROM CAST(? AS bigint))
            FROM assets WHERE id=?`, string(wantTags), string(wantMeta), groupID, id).Row().Scan(&ok)
		if err != nil || !ok {
			t.Fatalf("unexpected database JSONB or group: %v", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Tags, tags) || !reflect.DeepEqual(got.Metadata, meta) || !reflect.DeepEqual(got.GroupID, groupID) {
			t.Fatal("GetByID did not return expected JSON or group")
		}
		var response struct {
			Tags     []string       `json:"tags"`
			Metadata map[string]any `json:"metadata"`
			GroupID  *int64         `json:"group_id"`
		}
		if err := json.Unmarshal(api.request(http.MethodGet, path, nil), &response); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(response.Tags, tags) || !reflect.DeepEqual(response.Metadata, meta) || !reflect.DeepEqual(response.GroupID, groupID) {
			t.Fatal("GET did not return expected JSON or group")
		}
	}
	put := func(wantGroup string) {
		t.Helper()
		var response struct {
			GroupName string `json:"group_name"`
		}
		if err := json.Unmarshal(api.request(http.MethodPut, path, body), &response); err != nil {
			t.Fatal(err)
		}
		if response.GroupName != wantGroup {
			t.Fatalf("PUT group_name = %q, want %q", response.GroupName, wantGroup)
		}
	}
	check([]string{"old"}, map[string]any{"os": "old"}, &group)
	body["tags"], body["metadata"], body["group_id"] = []string{}, map[string]any{}, nil
	body["description"], body["provider"] = "", ""
	put("")
	check([]string{}, map[string]any{}, nil)
	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != "" || got.Provider != "" || got.GroupName != "" {
		t.Fatal("zero-value fields were not cleared")
	}

	tags, meta := []string{"prod", "hk"}, map[string]any{"os": "linux"}
	body["tags"], body["metadata"], body["group_id"] = tags, meta, group
	put("UpdateGroup")
	check(tags, meta, &group)

	delete(body, "group_id")
	body["tags"], body["metadata"] = nil, nil
	put("UpdateGroup")
	check([]string{}, map[string]any{}, &group)

	// The original repository method must never implicitly change membership.
	got, err = repo.GetByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	got.GroupID = nil
	got.Tags, got.Metadata = tags, meta
	if err := repo.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	check(tags, meta, &group)
	got.Tags, got.Metadata = nil, nil
	if err := repo.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	check([]string{}, map[string]any{}, &group)
}
