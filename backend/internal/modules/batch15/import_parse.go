package batch15

import (
	"encoding/csv"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxImportBytes = 1 << 20
const MaxImportRows = 500

var columnNames = []string{"name", "host", "port", "type", "group_name", "credential_name", "tags"}

type ImportRequest struct {
	Text             string `json:"text"`
	DryRun           bool   `json:"dry_run"`
	SkipDuplicates   bool   `json:"skip_duplicates"`
	AutoCreateGroups bool   `json:"auto_create_groups"`
}

type ImportAsset struct {
	Name           string   `json:"name"`
	Host           string   `json:"host"`
	Port           int      `json:"port"`
	Type           string   `json:"type"`
	GroupName      string   `json:"group_name"`
	CredentialName string   `json:"credential_name"`
	Tags           []string `json:"tags"`
}

type ImportRow struct {
	Line int `json:"line"`
	ImportAsset
	Status      string `json:"status"`
	Reason      string `json:"reason"`
	GroupAction string `json:"group_action,omitempty"`
	AssetID     *int64 `json:"asset_id,omitempty"`
}

type ImportResponse struct {
	DryRun    bool        `json:"dry_run"`
	BatchID   string      `json:"batch_id,omitempty"`
	Total     int         `json:"total"`
	Valid     int         `json:"valid"`
	Duplicate int         `json:"duplicate"`
	Invalid   int         `json:"invalid"`
	Success   int         `json:"success"`
	Skipped   int         `json:"skipped"`
	Failed    int         `json:"failed"`
	Rows      []ImportRow `json:"rows"`
}

func formulaPrefix(value string) bool {
	if value == "" {
		return false
	}
	switch value[0] {
	case '=', '+', '-', '@':
		return true
	default:
		return false
	}
}

func normalizedHost(input string) (string, error) {
	host := strings.TrimSpace(input)
	if len(host) == 0 || len(host) > 255 || strings.ContainsAny(host, "/\\@%?#") {
		return "", errors.New("主机格式无效")
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
		if !strings.Contains(host, ":") {
			return "", errors.New("主机格式无效")
		}
	}
	if address, err := netip.ParseAddr(host); err == nil {
		return address.String(), nil
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if strings.Contains(host, ":") || len(host) > 253 || host == "" {
		return "", errors.New("主机格式无效")
	}
	// Do not silently treat malformed dotted IPv4 input as a DNS name.
	onlyNumeric := true
	for _, c := range host {
		if (c < '0' || c > '9') && c != '.' {
			onlyNumeric = false
			break
		}
	}
	if onlyNumeric {
		return "", errors.New("IPv4 地址无效")
	}
	for _, part := range strings.Split(host, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return "", errors.New("域名格式无效")
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", errors.New("域名格式无效")
			}
		}
	}
	return host, nil
}

func validText(s string, max int, required bool) bool {
	if !utf8.ValidString(s) || len(s) > max || (required && s == "") {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func normalType(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "server", "linux", "ssh", "linux_server":
		return "server"
	case "rdp_server", "windows", "rdp", "windows_server":
		return "rdp_server"
	default:
		return ""
	}
}

func parseTags(input string) ([]string, error) {
	out := make([]string, 0)
	seen := map[string]bool{}
	for _, v := range strings.FieldsFunc(input, func(c rune) bool { return c == ';' || c == '|' || c == ',' || c == '，' || c == '；' }) {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if !validText(v, 64, true) {
			return nil, errors.New("标签长度或字符无效")
		}
		if formulaPrefix(v) {
			return nil, errors.New("标签不能以电子表格公式字符开头")
		}
		if !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
		if len(out) > 100 {
			return nil, errors.New("标签数量超过 100")
		}
	}
	return out, nil
}

func projectRecord(line int, fields []string) ImportRow {
	row := ImportRow{Line: line, Status: "invalid", ImportAsset: ImportAsset{Tags: make([]string, 0)}}
	if len(fields) < 4 || len(fields) > 7 {
		row.Reason = "每行须有 4 至 7 个 CSV 字段"
		return row
	}
	for _, f := range fields {
		if !validText(f, 4096, false) {
			row.Reason = "字段过长或含控制字符"
			return row
		}
	}
	var v [7]string
	for i, f := range fields {
		v[i] = strings.TrimSpace(f)
	}
	if !validText(v[0], 128, true) {
		row.Reason = "名称不能为空或超过 128 字节"
		return row
	}
	if formulaPrefix(v[0]) {
		row.Reason = "名称不能以电子表格公式字符开头"
		return row
	}
	row.Name = v[0]
	host, err := normalizedHost(v[1])
	if err != nil {
		row.Reason = err.Error()
		return row
	}
	row.Host = host
	port, err := strconv.Atoi(v[2])
	if err != nil || port < 1 || port > 65535 {
		row.Reason = "端口须为 1 至 65535 的整数"
		return row
	}
	row.Port = port
	row.Type = normalType(v[3])
	if row.Type == "" {
		row.Reason = "仅支持 Linux/SSH 和 Windows/RDP 服务器"
		return row
	}
	if !validText(v[4], 100, false) || !validText(v[5], 128, false) {
		row.Reason = "分组或凭证名称过长"
		return row
	}
	row.GroupName, row.CredentialName = v[4], v[5]
	tags, err := parseTags(v[6])
	if err != nil {
		row.Reason = err.Error()
		return row
	}
	row.Tags = tags
	row.Status = "valid"
	row.Reason = "格式正确"
	return row
}

func isHeader(fields []string) bool {
	if len(fields) < 4 || len(fields) > 7 {
		return false
	}
	for i, f := range fields {
		if strings.ToLower(strings.TrimSpace(f)) != columnNames[i] {
			return false
		}
	}
	return true
}

// CSV reader tracks physical line positions; malformed quoted records are
// invalid rows. Empty lines are ignored. No DNS resolution or network IO.
func ParseImport(text string) ([]ImportRow, error) {
	if len(text) == 0 || len(text) > MaxImportBytes || !utf8.ValidString(text) {
		return nil, ErrInvalid
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\uFEFF")))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	out := make([]ImportRow, 0)
	first := true
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if len(out) >= MaxImportRows {
			return nil, ErrInvalid
		}
		if err != nil {
			var csvErr *csv.ParseError
			if !errors.As(err, &csvErr) {
				return nil, ErrInvalid
			}
			out = append(out, ImportRow{Line: csvErr.StartLine, Status: "invalid", Reason: "CSV 引号或字段格式错误", ImportAsset: ImportAsset{Tags: make([]string, 0)}})
			first = false
			continue
		}
		line, _ := reader.FieldPos(0)
		if first && isHeader(fields) {
			first = false
			continue
		}
		first = false
		out = append(out, projectRecord(line, fields))
	}
	if len(out) == 0 {
		return nil, ErrInvalid
	}
	return out, nil
}

func endpointKey(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }
