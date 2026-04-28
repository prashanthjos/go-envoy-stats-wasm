package main

import "strings"

type pluginConfig struct {
	ExcludePrefixes    []string
	RenameWithPrefix   bool
	GlobalTagsFromNode bool
}

type parsedMetric struct {
	Name  string
	Value uint64
	Delta uint64 // counters only
	Index int
}

// parsePluginConfig is a minimal JSON parser that avoids encoding/json
// (which pulls in fmt → fd_write and crashes in Envoy's V8 sandbox).
// It handles exactly the three fields our config needs.
func parsePluginConfig(data []byte) pluginConfig {
	s := string(data)
	var cfg pluginConfig

	cfg.RenameWithPrefix = jsonBool(s, "rename_with_prefix")
	cfg.GlobalTagsFromNode = jsonBool(s, "global_tags_from_node")
	cfg.ExcludePrefixes = jsonStringArray(s, "exclude_prefixes")

	return cfg
}

func jsonBool(s, key string) bool {
	idx := strings.Index(s, `"`+key+`"`)
	if idx < 0 {
		return false
	}
	after := s[idx+len(key)+2:]
	colon := strings.IndexByte(after, ':')
	if colon < 0 {
		return false
	}
	val := strings.TrimSpace(after[colon+1:])
	return strings.HasPrefix(val, "true")
}

// extractStringValue decodes a raw GetProperty result that may be a plain
// string or a protobuf google.protobuf.Value (string_value field 3, wire
// type 2 → tag byte 0x1a, then varint length, then string bytes).
func extractStringValue(raw []byte) string {
	if isPlainString(raw) {
		return string(raw)
	}
	// protobuf Value, field 3 (string_value), wire type LEN: tag = 0x1a
	if len(raw) >= 2 && raw[0] == 0x1a {
		strLen := int(raw[1])
		if len(raw) >= 2+strLen {
			return string(raw[2 : 2+strLen])
		}
	}
	return string(raw)
}

func isPlainString(b []byte) bool {
	for _, c := range b {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' {
			return false
		}
	}
	return true
}

func jsonStringArray(s, key string) []string {
	idx := strings.Index(s, `"`+key+`"`)
	if idx < 0 {
		return nil
	}
	rest := s[idx:]
	open := strings.IndexByte(rest, '[')
	if open < 0 {
		return nil
	}
	close := strings.IndexByte(rest[open:], ']')
	if close < 0 {
		return nil
	}
	inner := rest[open+1 : open+close]

	var result []string
	for len(inner) > 0 {
		q1 := strings.IndexByte(inner, '"')
		if q1 < 0 {
			break
		}
		q2 := strings.IndexByte(inner[q1+1:], '"')
		if q2 < 0 {
			break
		}
		result = append(result, inner[q1+1:q1+1+q2])
		inner = inner[q1+1+q2+1:]
	}
	return result
}
