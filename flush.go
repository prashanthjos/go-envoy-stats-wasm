package main

import (
	"strings"

	"github.com/tetratelabs/proxy-wasm-go-sdk/proxywasm"
)

// ---------------------------------------------------------------------------
// Filtering helpers
// ---------------------------------------------------------------------------

func (ctx *statsPluginContext) shouldKeep(name string) bool {
	for _, prefix := range ctx.config.ExcludePrefixes {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	return true
}

func (ctx *statsPluginContext) filterMetrics(metrics []parsedMetric) []parsedMetric {
	kept := make([]parsedMetric, 0, len(metrics))
	for _, m := range metrics {
		if ctx.shouldKeep(m.Name) {
			kept = append(kept, m)
		}
	}
	return kept
}

func (ctx *statsPluginContext) filterHistograms(names []string) []int {
	kept := make([]int, 0, len(names))
	for i, name := range names {
		if ctx.shouldKeep(name) {
			kept = append(kept, i)
		}
	}
	return kept
}

// ---------------------------------------------------------------------------
// onStatsUpdate — orchestrator (called per flush)
// ---------------------------------------------------------------------------

func (ctx *statsPluginContext) onStatsUpdate(resultSize int) {
	// FF #1 — deferred from OnPluginStart; the host only registers the
	// stats_filter_* foreign functions during the flush callback.
	ctx.sendGlobalTagsOnce()

	// 1. Read and parse the binary counter/gauge buffer.
	//    The host already serialized the data; resultSize is its byte length.
	rawBuf, err := getStatsBuffer(bufferTypeCallData, 0, resultSize)
	if err != nil {
		proxywasm.LogWarnf("failed to read stats buffer: %v", err)
		return
	}
	counters, gauges := parseStatsBuffer(rawBuf)
	proxywasm.LogInfof("stats flush: parsed %d counters, %d gauges (%d bytes)",
		len(counters), len(gauges), resultSize)

	// 2. FF #2 — stats_filter_get_histograms
	histogramNames := getHistograms()

	// 3. FF #3 — stats_filter_get_all_metric_tags (bulk, log counts)
	getAllMetricTags()

	// 4. FF #4 — stats_filter_get_metric_tags for first counter
	if len(counters) > 0 {
		getMetricTags(1, 0)
	}

	// 5. Apply filtering.
	keptCounters := ctx.filterMetrics(counters)
	keptGauges := ctx.filterMetrics(gauges)
	keptHistIdxs := ctx.filterHistograms(histogramNames)
	totalKept := len(keptCounters) + len(keptGauges) + len(keptHistIdxs)
	proxywasm.LogInfof("filtering: kept %d counters, %d gauges, %d histograms (total %d)",
		len(keptCounters), len(keptGauges), len(keptHistIdxs), totalKept)

	// 6. FF #5 — stats_filter_set_name_overrides
	if ctx.config.RenameWithPrefix {
		setNameOverrides(keptCounters, keptGauges, keptHistIdxs, histogramNames)
	}

	// 7. FF #6 — stats_filter_inject_metrics
	injectMetrics(totalKept)

	// 8. FF #7 — stats_filter_emit
	emitMetrics(keptCounters, keptGauges, keptHistIdxs)
}
