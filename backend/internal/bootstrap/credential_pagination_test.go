package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/credentials"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
)

func TestCredentialVisibilityBeforePagination(t *testing.T) {
	server, api, _ := newSmokeSession(t)
	db := server.db
	group := objectID(t, api.request(http.MethodPost, "/api/v1/asset-groups", map[string]any{"name": "scope", "color": "#409eff"}))
	asset := objectID(t, api.request(http.MethodPost, "/api/v1/assets", map[string]any{
		"code": "visible", "type": "server", "host": "192.0.2.20", "name": "test", "port": 22, "group_id": group,
	}))
	create := func(name string, scope any) int64 {
		return objectID(t, api.request(http.MethodPost, "/api/v1/credentials", map[string]any{
			"name": name, "credential_type": "ssh_password", "username": "root", "secret": "test-only", "asset_id": scope,
		}))
	}
	visible := create("scoped", asset)
	newest := create("unscoped", nil)
	var page credentials.ListResponse
	if err := json.Unmarshal(api.request(http.MethodGet, "/api/v1/credentials?page=1&page_size=1", nil), &page); err != nil {
		t.Fatal(err)
	}
	if page.Pagination.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != newest {
		t.Fatal("wrong global total or order")
	}
	user := models.User{Username: "scope_reader", Status: 1, PasswordHash: "not-a-login"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	svc := credentials.NewService(repository.NewCredentialRepository(db), nil)
	check := func(n int) {
		t.Helper()
		result, err := svc.ListForUser(context.Background(), user.ID, 1, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		if result.Pagination.Total != int64(n) || len(result.Items) != n || (n == 1 && result.Items[0].ID != visible) {
			t.Fatal("visibility or pagination mismatch")
		}
	}
	check(0)
	if err := db.Exec("INSERT INTO user_asset_groups(user_id,group_id) VALUES (?,?)", user.ID, group).Error; err != nil {
		t.Fatal(err)
	}
	check(1)
	if err := db.Model(&user).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	check(0)

	binding := fmt.Sprintf("/api/v1/assets/%d/credentials", asset)
	path := fmt.Sprintf("/api/v1/credentials/%d", newest)
	api.request(http.MethodPut, binding, map[string]any{"credential_id": newest})
	read := func() credentials.CredentialResponse {
		t.Helper()
		var result credentials.CredentialResponse
		raw := api.request(http.MethodGet, path, nil)
		if bytes.Contains(raw, []byte("test-only")) || bytes.Contains(raw, []byte("ciphertext")) {
			t.Fatal("unexpected secret material in credential response")
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	bound := read()
	if bound.AssetID == nil || *bound.AssetID != asset || !bound.SecretConfigured {
		t.Fatal("binding not persisted")
	}
	api.request(http.MethodPut, path, map[string]any{
		"name": "updated", "username": bound.Username, "asset_id": bound.AssetID, "credential_type": bound.CredentialType, "secret": "test-only-updated",
	})
	updated := read()
	if updated.AssetID == nil || *updated.AssetID != asset || updated.Name != "updated" {
		t.Fatal("credential update lost binding")
	}
	api.request(http.MethodPut, binding, map[string]any{"credential_id": nil})
	if read().AssetID != nil {
		t.Fatal("credential still bound")
	}
	api.request(http.MethodDelete, path, nil)
	var final credentials.ListResponse
	if err := json.Unmarshal(api.request(http.MethodGet, "/api/v1/credentials?page=1&page_size=100", nil), &final); err != nil {
		t.Fatal(err)
	}
	if final.Pagination.Total != 1 || len(final.Items) != 1 || final.Items[0].ID != visible {
		t.Fatal("deleted credential still listed")
	}
}
