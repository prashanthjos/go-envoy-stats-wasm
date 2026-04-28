package main

import (
	"encoding/binary"

	"github.com/tetratelabs/proxy-wasm-go-sdk/proxywasm"
	"github.com/tetratelabs/proxy-wasm-go-sdk/proxywasm/types"
)

// ---------------------------------------------------------------------------
// VMContext
// ---------------------------------------------------------------------------

type vmContext struct {
	types.DefaultVMContext
}

var pluginContexts = map[uint32]*statsPluginContext{}

func (*vmContext) NewPluginContext(contextID uint32) types.PluginContext {
	ctx := &statsPluginContext{contextID: contextID}
	pluginContexts[contextID] = ctx
	return ctx
}

// ---------------------------------------------------------------------------
// PluginContext
// ---------------------------------------------------------------------------

type statsPluginContext struct {
	types.DefaultPluginContext
	contextID       uint32
	config          pluginConfig
	globalTagsWire  []byte // serialized once at startup, sent on first flush
	globalTagsSent  bool
}

func (ctx *statsPluginContext) OnPluginStart(pluginConfigurationSize int) types.OnPluginStartStatus {
	data, err := proxywasm.GetPluginConfiguration()
	if err != nil && err != types.ErrorStatusNotFound {
		proxywasm.LogWarnf("failed to read plugin configuration: %v", err)
		return types.OnPluginStartStatusFailed
	}

	proxywasm.LogInfof("raw plugin config (%d bytes): %s", len(data), string(data))

	if len(data) > 0 {
		ctx.config = parsePluginConfig(data)
	}

	proxywasm.LogInfof("stats-filter started: exclude_prefixes=%v rename_with_prefix=%v global_tags_from_node=%v",
		ctx.config.ExcludePrefixes, ctx.config.RenameWithPrefix, ctx.config.GlobalTagsFromNode)

	// Resolve node metadata now (GetProperty works during OnPluginStart).
	// The actual FF call happens on the first stats flush, where the
	// stats_filter_* foreign functions are registered by the host.
	if ctx.config.GlobalTagsFromNode {
		ctx.resolveGlobalTags()
	}

	return types.OnPluginStartStatusOK
}

// ---------------------------------------------------------------------------
// FF #1: stats_filter_set_global_tags
// ---------------------------------------------------------------------------

// resolveGlobalTags reads node metadata via GetProperty (available during
// OnPluginStart) and serializes the wire format. The actual foreign function
// call is deferred to the first stats flush where the host has the FF registered.
func (ctx *statsPluginContext) resolveGlobalTags() {
	tags := make([][2]string, 0, 8)

	type stringProp struct {
		primary  []string
		fallback []string
		tagName  string
	}
	stringProps := []stringProp{
		{[]string{"node", "id"}, []string{"xds", "node", "id"}, "node_id"},
		{[]string{"node", "cluster"}, []string{"xds", "node", "cluster"}, "node_cluster"},
		{[]string{"node", "locality", "region"}, []string{"xds", "node", "locality", "region"}, "region"},
	}
	for _, sp := range stringProps {
		raw, err := proxywasm.GetProperty(sp.primary)
		if err != nil || len(raw) == 0 {
			raw, err = proxywasm.GetProperty(sp.fallback)
		}
		if err != nil || len(raw) == 0 {
			proxywasm.LogWarnf("property %v not available: %v", sp.primary, err)
			continue
		}
		tags = append(tags, [2]string{sp.tagName, string(raw)})
		proxywasm.LogInfof("global tag %s = %s", sp.tagName, string(raw))
	}

	metadataFields := [][2]string{
		{"datacenter", "datacenter"},
		{"superpod", "superpod"},
		{"pod", "pod"},
	}
	for _, mf := range metadataFields {
		field, tagName := mf[0], mf[1]
		raw, err := proxywasm.GetProperty([]string{"node", "metadata", field})
		if err != nil || len(raw) == 0 {
			raw, err = proxywasm.GetProperty([]string{"xds", "node", "metadata", field})
		}
		if err != nil || len(raw) == 0 {
			proxywasm.LogWarnf("property node.metadata.%s not available: %v", field, err)
			continue
		}
		value := extractStringValue(raw)
		if value != "" {
			tags = append(tags, [2]string{tagName, value})
			proxywasm.LogInfof("global tag %s = %s", tagName, value)
		}
	}

	if len(tags) == 0 {
		proxywasm.LogInfof("no global tags resolved from node metadata")
		return
	}

	// Serialize wire format and store for the first flush.
	size := 4
	for _, t := range tags {
		size += 4 + len(t[0]) + 4 + len(t[1])
	}
	wire := make([]byte, size)
	off := 0
	binary.LittleEndian.PutUint32(wire[off:], uint32(len(tags)))
	off += 4
	for _, t := range tags {
		binary.LittleEndian.PutUint32(wire[off:], uint32(len(t[0])))
		off += 4
		copy(wire[off:], t[0])
		off += len(t[0])
		binary.LittleEndian.PutUint32(wire[off:], uint32(len(t[1])))
		off += 4
		copy(wire[off:], t[1])
		off += len(t[1])
	}

	ctx.globalTagsWire = wire
	proxywasm.LogInfof("resolved %d global tags (%d bytes), will send on first flush", len(tags), len(wire))
}

// sendGlobalTagsOnce calls stats_filter_set_global_tags on the first flush.
func (ctx *statsPluginContext) sendGlobalTagsOnce() {
	if ctx.globalTagsSent || len(ctx.globalTagsWire) == 0 {
		return
	}
	ctx.globalTagsSent = true
	_, err := proxywasm.CallForeignFunction("stats_filter_set_global_tags", ctx.globalTagsWire)
	if err != nil {
		proxywasm.LogWarnf("stats_filter_set_global_tags failed: %v", err)
	} else {
		proxywasm.LogInfof("stats_filter_set_global_tags: sent %d bytes", len(ctx.globalTagsWire))
	}
}
