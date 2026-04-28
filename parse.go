package main

import "encoding/binary"

// parseStatsBuffer decodes the binary buffer delivered with proxy_on_stats.
// Layout: two consecutive blocks (counters, gauges). Each block:
//
//	[block_size: u32][type: u32][count: u32]
//	per metric: [name_len: u32][name bytes][pad-to-8][value: u64][delta: u64 (counters)]
func parseStatsBuffer(buf []byte) (counters, gauges []parsedMetric) {
	off := 0
	for off < len(buf) {
		if off+12 > len(buf) {
			break
		}
		blockSize := int(binary.LittleEndian.Uint32(buf[off:]))
		metricType := binary.LittleEndian.Uint32(buf[off+4:])
		count := int(binary.LittleEndian.Uint32(buf[off+8:]))

		blockEnd := off + 4 + blockSize
		if blockEnd > len(buf) {
			blockEnd = len(buf)
		}

		moff := off + 12
		for i := 0; i < count && moff < blockEnd; i++ {
			if moff+4 > len(buf) {
				break
			}
			nameLen := int(binary.LittleEndian.Uint32(buf[moff:]))
			moff += 4

			if moff+nameLen > len(buf) {
				break
			}
			name := string(buf[moff : moff+nameLen])
			moff += nameLen

			if rem := moff % 8; rem != 0 {
				moff += 8 - rem
			}

			if moff+8 > len(buf) {
				break
			}
			value := binary.LittleEndian.Uint64(buf[moff:])
			moff += 8

			var delta uint64
			if metricType == 1 {
				if moff+8 > len(buf) {
					break
				}
				delta = binary.LittleEndian.Uint64(buf[moff:])
				moff += 8
			}

			m := parsedMetric{Name: name, Value: value, Delta: delta, Index: i}
			switch metricType {
			case 1:
				counters = append(counters, m)
			case 2:
				gauges = append(gauges, m)
			}
		}

		off = blockEnd
	}
	return
}
