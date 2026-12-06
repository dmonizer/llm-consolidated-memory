package render

import (
	"encoding/json"
	"fmt"
)

func FormatJSON(v any) (string, error) {
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode json: %w", err)
	}
	return string(encoded) + "\n", nil
}
