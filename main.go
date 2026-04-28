package main

import (
	_ "unsafe" // required for go:linkname

	"github.com/tetratelabs/proxy-wasm-go-sdk/proxywasm"
)

const bufferTypeCallData uint32 = 8

// getStatsBuffer links to the SDK's unexported getBuffer to read the
// stats-flush binary buffer (BufferTypeCallData = 8), which the SDK
// does not expose through its public API.
//
//go:linkname getStatsBuffer github.com/tetratelabs/proxy-wasm-go-sdk/proxywasm.getBuffer
func getStatsBuffer(bufType uint32, start, maxSize int) ([]byte, error)

func init() {
	proxywasm.SetVMContext(&vmContext{})
}

func main() {}

// envoy_on_stats_update — ABI export not provided by the Go SDK.
// Envoy's stat-sink WASM extension calls this on every stats flush.
// The host has already serialized counters+gauges into the CallData buffer;
// resultSize is the total byte length of that buffer.
//
//export envoy_on_stats_update
func envoyOnStatsUpdate(contextID uint32, resultSize uint32) {
	ctx, ok := pluginContexts[contextID]
	if !ok {
		proxywasm.LogWarnf("envoy_on_stats_update: unknown context %d", contextID)
		return
	}
	ctx.onStatsUpdate(int(resultSize))
}
