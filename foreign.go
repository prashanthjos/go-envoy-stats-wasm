package main

import (
	"encoding/binary"
	"strings"

	"github.com/tetratelabs/proxy-wasm-go-sdk/proxywasm"
)

// ---------------------------------------------------------------------------
// FF #2: stats_filter_get_histograms
// ---------------------------------------------------------------------------

func getHistograms() []string {
	resp, err := proxywasm.CallForeignFunction("stats_filter_get_histograms", nil)
	if err != nil {
		proxywasm.LogWarnf("stats_filter_get_histograms failed: %v", err)
		return nil
	}
	if len(resp) < 4 {
		return nil
	}

	count := int(binary.LittleEndian.Uint32(resp[:4]))
	off := 4
	names := make([]string, 0, count)
	for i := 0; i < count; i++ {
		if off+4 > len(resp) {
			break
		}
		nameLen := int(binary.LittleEndian.Uint32(resp[off:]))
		off += 4
		if off+nameLen > len(resp) {
			break
		}
		names = append(names, string(resp[off:off+nameLen]))
		off += nameLen
	}

	proxywasm.LogInfof("stats_filter_get_histograms: %d histograms", len(names))
	return names
}

// ---------------------------------------------------------------------------
// FF #3: stats_filter_get_all_metric_tags
// ---------------------------------------------------------------------------

func getAllMetricTags() {
	resp, err := proxywasm.CallForeignFunction("stats_filter_get_all_metric_tags", nil)
	if err != nil {
		proxywasm.LogWarnf("stats_filter_get_all_metric_tags failed: %v", err)
		return
	}

	off := 0
	for _, typeName := range []string{"counters", "gauges", "histograms"} {
		if off+4 > len(resp) {
			break
		}
		metricCount := int(binary.LittleEndian.Uint32(resp[off:]))
		off += 4

		totalTags := 0
		for i := 0; i < metricCount; i++ {
			if off+4 > len(resp) {
				break
			}
			tagCount := int(binary.LittleEndian.Uint32(resp[off:]))
			off += 4
			totalTags += tagCount

			for j := 0; j < tagCount; j++ {
				if off+4 > len(resp) {
					break
				}
				nLen := int(binary.LittleEndian.Uint32(resp[off:]))
				off += 4 + nLen
				if off+4 > len(resp) {
					break
				}
				vLen := int(binary.LittleEndian.Uint32(resp[off:]))
				off += 4 + vLen
			}
		}

		proxywasm.LogInfof("stats_filter_get_all_metric_tags: %s — %d metrics, %d total tags",
			typeName, metricCount, totalTags)
	}
}

// ---------------------------------------------------------------------------
// FF #4: stats_filter_get_metric_tags
// ---------------------------------------------------------------------------

func getMetricTags(metricType uint32, index uint32) {
	wire := make([]byte, 8)
	binary.LittleEndian.PutUint32(wire[0:], metricType)
	binary.LittleEndian.PutUint32(wire[4:], index)

	resp, err := proxywasm.CallForeignFunction("stats_filter_get_metric_tags", wire)
	if err != nil {
		proxywasm.LogWarnf("stats_filter_get_metric_tags(type=%d, idx=%d) failed: %v", metricType, index, err)
		return
	}
	if len(resp) < 4 {
		proxywasm.LogInfof("stats_filter_get_metric_tags(type=%d, idx=%d): empty response", metricType, index)
		return
	}

	tagCount := int(binary.LittleEndian.Uint32(resp[:4]))
	off := 4
	pairs := make([]string, 0, tagCount)
	for i := 0; i < tagCount; i++ {
		if off+4 > len(resp) {
			break
		}
		nLen := int(binary.LittleEndian.Uint32(resp[off:]))
		off += 4
		if off+nLen > len(resp) {
			break
		}
		name := string(resp[off : off+nLen])
		off += nLen

		if off+4 > len(resp) {
			break
		}
		vLen := int(binary.LittleEndian.Uint32(resp[off:]))
		off += 4
		if off+vLen > len(resp) {
			break
		}
		value := string(resp[off : off+vLen])
		off += vLen

		pairs = append(pairs, name+"="+value)
	}

	proxywasm.LogInfof("stats_filter_get_metric_tags(type=%d, idx=%d): %d tags [%s]",
		metricType, index, tagCount, strings.Join(pairs, ", "))
}

// ---------------------------------------------------------------------------
// FF #5: stats_filter_set_name_overrides
// ---------------------------------------------------------------------------

func setNameOverrides(counters, gauges []parsedMetric, histIdxs []int, histNames []string) {
	type override struct {
		metricType uint32
		index      uint32
		newName    string
	}

	var overrides []override
	for _, m := range counters {
		overrides = append(overrides, override{1, uint32(m.Index), "envoy." + m.Name})
	}
	for _, m := range gauges {
		overrides = append(overrides, override{2, uint32(m.Index), "envoy." + m.Name})
	}
	for _, idx := range histIdxs {
		if idx < len(histNames) {
			overrides = append(overrides, override{3, uint32(idx), "envoy." + histNames[idx]})
		}
	}

	if len(overrides) == 0 {
		return
	}

	// Wire: [count: u32] per entry: [type: u32][index: u32][name_len: u32][name]
	size := 4
	for _, o := range overrides {
		size += 4 + 4 + 4 + len(o.newName)
	}

	wire := make([]byte, size)
	off := 0
	binary.LittleEndian.PutUint32(wire[off:], uint32(len(overrides)))
	off += 4
	for _, o := range overrides {
		binary.LittleEndian.PutUint32(wire[off:], o.metricType)
		off += 4
		binary.LittleEndian.PutUint32(wire[off:], o.index)
		off += 4
		binary.LittleEndian.PutUint32(wire[off:], uint32(len(o.newName)))
		off += 4
		copy(wire[off:], o.newName)
		off += len(o.newName)
	}

	_, err := proxywasm.CallForeignFunction("stats_filter_set_name_overrides", wire)
	if err != nil {
		proxywasm.LogWarnf("stats_filter_set_name_overrides failed: %v", err)
	} else {
		proxywasm.LogInfof("stats_filter_set_name_overrides: %d overrides applied", len(overrides))
	}
}

// ---------------------------------------------------------------------------
// FF #6: stats_filter_inject_metrics
// ---------------------------------------------------------------------------

func injectMetrics(totalKept int) {
	counterName := "wasm_filter.metrics_emitted"
	gaugeName := "wasm_filter.flush_latency_us"

	// Wire:
	//   [counter_count: u32]
	//   per counter: [name_len: u32][name][value: u64][tag_count: u32]
	//   [gauge_count: u32]
	//   per gauge:   [name_len: u32][name][value: u64][tag_count: u32]
	size := 4 + (4 + len(counterName) + 8 + 4) +
		4 + (4 + len(gaugeName) + 8 + 4)

	wire := make([]byte, size)
	off := 0

	binary.LittleEndian.PutUint32(wire[off:], 1) // 1 counter
	off += 4
	binary.LittleEndian.PutUint32(wire[off:], uint32(len(counterName)))
	off += 4
	copy(wire[off:], counterName)
	off += len(counterName)
	binary.LittleEndian.PutUint64(wire[off:], uint64(totalKept))
	off += 8
	binary.LittleEndian.PutUint32(wire[off:], 0) // 0 extra tags
	off += 4

	binary.LittleEndian.PutUint32(wire[off:], 1) // 1 gauge
	off += 4
	binary.LittleEndian.PutUint32(wire[off:], uint32(len(gaugeName)))
	off += 4
	copy(wire[off:], gaugeName)
	off += len(gaugeName)
	binary.LittleEndian.PutUint64(wire[off:], 0) // placeholder
	off += 8
	binary.LittleEndian.PutUint32(wire[off:], 0)
	off += 4

	_, err := proxywasm.CallForeignFunction("stats_filter_inject_metrics", wire)
	if err != nil {
		proxywasm.LogWarnf("stats_filter_inject_metrics failed: %v", err)
	} else {
		proxywasm.LogInfof("stats_filter_inject_metrics: injected 2 synthetic metrics")
	}
}

// ---------------------------------------------------------------------------
// FF #7: stats_filter_emit
// ---------------------------------------------------------------------------

func emitMetrics(counters, gauges []parsedMetric, histIdxs []int) {
	// Wire: packed u32 arrays
	//   [counter_count][idx…] [gauge_count][idx…] [hist_count][idx…]
	size := 4*(1+len(counters)) + 4*(1+len(gauges)) + 4*(1+len(histIdxs))
	wire := make([]byte, size)
	off := 0

	binary.LittleEndian.PutUint32(wire[off:], uint32(len(counters)))
	off += 4
	for _, m := range counters {
		binary.LittleEndian.PutUint32(wire[off:], uint32(m.Index))
		off += 4
	}

	binary.LittleEndian.PutUint32(wire[off:], uint32(len(gauges)))
	off += 4
	for _, m := range gauges {
		binary.LittleEndian.PutUint32(wire[off:], uint32(m.Index))
		off += 4
	}

	binary.LittleEndian.PutUint32(wire[off:], uint32(len(histIdxs)))
	off += 4
	for _, idx := range histIdxs {
		binary.LittleEndian.PutUint32(wire[off:], uint32(idx))
		off += 4
	}

	_, err := proxywasm.CallForeignFunction("stats_filter_emit", wire)
	if err != nil {
		proxywasm.LogWarnf("stats_filter_emit failed: %v", err)
	} else {
		proxywasm.LogInfof("stats_filter_emit: emitted %d counters, %d gauges, %d histograms",
			len(counters), len(gauges), len(histIdxs))
	}
}
