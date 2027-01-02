package bootstrap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

func TestSecondarySessionAndReveal(t *testing.T) {
	server, api, login := newSmokeSession(t)
	db := server.db
	const secret = "Demo-Secret-Not-Logged-25!"
	const secondary = "独立密码25!"
	const changed = "Next-Secondary-25!"
	const bad = "Wrong-Password-25!"
	const update = "/api/v1/auth/secondary-password"
	const creds = "/api/v1/credentials"
	var user struct {
		Configured bool  `json:"secondary_password_configured"`
		ID         int64 `json:"id"`
	}
	me := func(want bool) {
		data := api.request("GET", "/api/v1/auth/me", nil)
		if json.Unmarshal(data, &user) != nil || user.Configured != want || !bytes.Contains(data, []byte("secondary_password_configured")) || bytes.Contains(data, []byte("secondary_password_hash")) {
			t.Fatal("invalid me response")
		}
	}
	me(false)
	id := objectID(t, api.request("POST", creds, map[string]any{"name": "Reveal demo", "credential_type": "ssh_password", "username": "root", "secret": secret}))
	path := fmt.Sprintf("%s/%d/reveal", creds, id)
	call := func(method, route string, body any, status int, fragment string) {
		t.Helper()
		encoded, _ := json.Marshal(body)
		req, err := http.NewRequest(method, api.base+route, bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+api.token)
		res, err := api.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status || !bytes.Contains(data, []byte(fragment)) {
			t.Fatalf("%s expected %d got %d or incorrect message", route, status, res.StatusCode)
		}
		if strings.HasSuffix(route, "/reveal") {
			if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Pragma") != "no-cache" {
				t.Fatal("missing cache headers")
			}
			if status != 200 && bytes.Contains(data, []byte(secret)) {
				t.Fatal("secret in error")
			}
		}
	}
	reveal := func(p string, status int, msg string) {
		t.Helper()
		call("POST", path, map[string]string{"secondary_password": p}, status, msg)
	}
	set := func(l, old, next string, status int, msg string) {
		t.Helper()
		call("PUT", update, map[string]string{"current_login_password": l, "current_secondary_password": old, "new_secondary_password": next}, status, msg)
	}
	reveal(secondary, 400, "请先在右上角用户菜单中设置二级操作密码")
	set(bad, "", secondary, 403, "当前登录密码错误")
	set(login, "", secondary, 200, "secondary_password_configured")
	me(true)
	loginResult := api.request("POST", "/api/v1/auth/login", map[string]string{"username": "smoke-admin", "password": login})
	if !bytes.Contains(loginResult, []byte(`"secondary_password_configured":true`)) || bytes.Contains(loginResult, []byte("secondary_password_hash")) {
		t.Fatal("incorrect login flags")
	}
	reveal(bad, 403, "二级操作密码错误")
	reveal(secondary, 200, secret)
	set(login, bad, changed, 403, "原二级操作密码错误")
	set(login, secondary, changed, 200, "secondary_password_configured")
	me(true)
	reveal(secondary, 403, "二级操作密码错误")
	asset := objectID(t, api.request("POST", "/api/v1/assets", map[string]any{"name": "Demo", "code": "asset25", "type": "server", "provider": "ssh", "host": "192.0.2.11", "port": 22, "metadata": map[string]any{}, "tags": []string{}}))
	if err := db.Model(&models.Credential{}).Where("id=?", id).Update("asset_id", asset).Error; err != nil {
		t.Fatal(err)
	}
	read := func() models.Credential {
		var item models.Credential
		if err := db.First(&item, id).Error; err != nil {
			t.Fatal(err)
		}
		return item
	}
	bound := objectID(t, api.request("POST", creds, map[string]any{"name": "Bound demo", "credential_type": "ssh_password", "username": "root", "asset_id": asset, "secret": secret}))
	call("POST", fmt.Sprintf("%s/%d/reveal", creds, bound), map[string]string{"secondary_password": changed}, 200, secret)
	before := read()
	reveal(changed, 200, secret)
	after := read()
	if !bytes.Equal(before.Ciphertext, after.Ciphertext) || !bytes.Equal(before.Nonce, after.Nonce) || !before.UpdatedAt.Equal(after.UpdatedAt) {
		t.Fatal("view modified legacy credential")
	}
	for _, route := range []string{creds, fmt.Sprintf("%s/%d", creds, id)} {
		b := api.request("GET", route, nil)
		if bytes.Contains(b, []byte(secret)) || bytes.Contains(b, []byte(`"secret":`)) {
			t.Fatal("plaintext in metadata")
		}
	}
	if err := db.Model(&models.Credential{}).Where("id=?", id).Update("ciphertext", []byte{0}).Error; err != nil {
		t.Fatal(err)
	}
	reveal(changed, 400, "该凭证未配置内容")
	if err := db.Model(&models.Credential{}).Where("id=?", id).Updates(map[string]any{"asset_id": nil, "ciphertext": before.Ciphertext}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.User{}).Where("id=?", user.ID).Update("is_superuser", false).Error; err != nil {
		t.Fatal(err)
	}
	reveal(changed, 404, "凭证不存在或无权查看")
	if err := db.Exec("DELETE FROM user_roles WHERE user_id=?", user.ID).Error; err != nil {
		t.Fatal(err)
	}
	reveal(changed, 403, "permission denied")
	var entries []models.AuditLog
	if err := db.Find(&entries).Error; err != nil {
		t.Fatal(err)
	}
	success, denied := 0, 0
	for _, entry := range entries {
		b, _ := json.Marshal(entry)
		for _, v := range []string{secret, login, secondary, changed, bad} {
			if bytes.Contains(b, []byte(v)) {
				t.Fatal("sensitive audit data")
			}
		}
		if entry.Action == "credential.reveal" && entry.ResourceID != fmt.Sprint(bound) {
			if entry.UserID == nil || *entry.UserID != user.ID || entry.ResourceID != fmt.Sprint(id) {
				t.Fatal("invalid audit identity")
			}
			if entry.Result == "success" {
				success++
				if entry.RequestData["credential_name"] != "Reveal demo" {
					t.Fatal("missing credential name")
				}
			} else {
				denied++
			}
		}
	}
	if success != 2 || denied != 6 {
		t.Fatalf("wrong reveal audit counts %d %d", success, denied)
	}
}

func TestSecondaryRevealBackoff(t *testing.T) {
	_, api, login := newSmokeSession(t)
	api.request("PUT", "/api/v1/auth/secondary-password", map[string]string{"current_login_password": login, "new_secondary_password": "strong-25!"})
	id := objectID(t, api.request("POST", "/api/v1/credentials", map[string]any{"name": "Demo", "credential_type": "ssh_password", "username": "root", "secret": "hidden25"}))
	for i := 0; i < 6; i++ {
		pass := "incorrect"
		if i == 5 {
			pass = "strong-25!"
		}
		req, err := http.NewRequest("POST", fmt.Sprintf("%s/api/v1/credentials/%d/reveal", api.base, id), strings.NewReader(fmt.Sprintf(`{"secondary_password":%q}`, pass)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+api.token)
		req.Header.Set("Content-Type", "application/json")
		res, err := api.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 403 || bytes.Contains(body, []byte("操作过于频繁")) != (i == 5) {
			t.Fatalf("backoff attempt %d failed", i+1)
		}
	}
	api.request("GET", "/api/v1/auth/me", nil)
}
