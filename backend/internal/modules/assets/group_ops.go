package assets

import (
	"encoding/json"
	"strconv"
	"strings"
)

func parseAssetGroupID(raw json.RawMessage, present bool) (bool, *int64, error) {
	if !present || len(raw) == 0 {
		return false, nil, nil
	}

	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "null" {
		return true, nil, nil
	}

	id, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || id <= 0 {
		return false, nil, ErrAssetGroupInvalid
	}

	return true, &id, nil
}
