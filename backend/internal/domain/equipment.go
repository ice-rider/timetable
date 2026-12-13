package domain

import "strings"

// NormalizeEquipment keeps distinct equipment names in source order.
func NormalizeEquipment(values []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range values {
		key := strings.ToLower(strings.Join(strings.Fields(v), " "))
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}
