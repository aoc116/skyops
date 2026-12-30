package assets

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeAssetGroupName(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"生产环境", "生产环境"},
		{"  生产环境  ", "生产环境"},
		{"测试环境", "测试环境"},
		{"", ""},
		{"   ", ""},
	}

	for _, test := range tests {
		got := normalizeAssetGroupName(test.input)
		if got != test.want {
			t.Fatalf("normalizeAssetGroupName(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestValidateAssetGroupRequest(t *testing.T) {
	tests := []struct {
		name  string
		color string
		valid bool
	}{
		{name: "生产环境", color: "#3478f6", valid: true},
		{name: "测试环境", color: "#20A879", valid: true},
		{name: "海外节点", color: "#a477e8", valid: true},
		{name: "", color: "#3478f6", valid: false},
		{name: "   ", color: "#3478f6", valid: false},
		{name: "生产环境", color: "red", valid: false},
		{name: "生产环境", color: "#12345", valid: false},
		{name: "生产环境", color: "#12345678", valid: false},
		{name: "生产环境", color: "#GGGGGG", valid: false},
	}

	for _, test := range tests {
		err := validateAssetGroupRequest(test.name, test.color)
		if test.valid && err != nil {
			t.Fatalf("valid group rejected: name=%q color=%q err=%v", test.name, test.color, err)
		}
		if !test.valid && err == nil {
			t.Fatalf("invalid group accepted: name=%q color=%q", test.name, test.color)
		}
	}
}

func TestNormalizeAssetGroupColor(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"", "#3478f6"},
		{"   ", "#3478f6"},
		{"#20A879", "#20a879"},
		{" #A477E8 ", "#a477e8"},
	}

	for _, test := range tests {
		got := normalizeAssetGroupColor(test.input)
		if got != test.want {
			t.Fatalf("normalizeAssetGroupColor(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestAssetGroupNameLength(t *testing.T) {
	valid := strings.Repeat("组", 100)
	if err := validateAssetGroupRequest(valid, "#3478f6"); err != nil {
		t.Fatalf("100-character group name rejected: %v", err)
	}

	invalid := strings.Repeat("组", 101)
	if err := validateAssetGroupRequest(invalid, "#3478f6"); err == nil {
		t.Fatal("101-character group name accepted")
	}
}

func TestValidAssetGroupColor(t *testing.T) {
	valid := []string{"#000000", "#ffffff", "#3478f6", "#20a879", "#a477e8"}
	for _, color := range valid {
		if !validAssetGroupColor(color) {
			t.Fatalf("valid color rejected: %s", color)
		}
	}

	invalid := []string{"", "3478f6", "#12", "#12345", "#12345678", "#GGGGGG", "javascript:alert(1)"}
	for _, color := range invalid {
		if validAssetGroupColor(color) {
			t.Fatalf("invalid color accepted: %s", color)
		}
	}
}

func TestAssetGroupInvalidColorReturnsError(t *testing.T) {
	err := validateAssetGroupRequest("生产环境", "javascript:alert(1)")
	if !errors.Is(err, ErrAssetGroupInvalid) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestParseAssetGroupID(t *testing.T) {
	omitted, id, err := parseAssetGroupID(nil, false)
	if err != nil || omitted || id != nil {
		t.Fatalf("omitted group_id = (%v, %v, %v)", omitted, id, err)
	}

	clear, id, err := parseAssetGroupID([]byte("null"), true)
	if err != nil || !clear || id != nil {
		t.Fatalf("null group_id = (%v, %v, %v)", clear, id, err)
	}

	set, id, err := parseAssetGroupID([]byte("12"), true)
	if err != nil || !set || id == nil || *id != 12 {
		t.Fatalf("numeric group_id = (%v, %v, %v)", set, id, err)
	}

	if _, _, err := parseAssetGroupID([]byte("0"), true); !errors.Is(err, ErrAssetGroupInvalid) {
		t.Fatalf("zero group_id error = %v", err)
	}
}
