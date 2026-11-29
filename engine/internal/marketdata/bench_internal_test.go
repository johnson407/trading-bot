package marketdata

import (
	"testing"
)

func BenchmarkApplyMessageTrade(b *testing.B) {
	feed := New(Config{}, nil, nil)
	feed.SetSymbols([]string{"BTCUSDT"})
	frame := []byte(`{"stream":"btcusdt@trade","data":{"e":"trade","E":1700000000000,"s":"BTCUSDT","t":123456789,"p":"100.5","q":"0.01","T":1700000000000,"m":false}}`)

	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		feed.applyMessage(frame)
	}
}

func BenchmarkApplyMessageBookTicker(b *testing.B) {
	feed := New(Config{}, nil, nil)
	feed.SetSymbols([]string{"BTCUSDT"})
	frame := []byte(`{"stream":"btcusdt@bookTicker","data":{"u":400900217,"s":"BTCUSDT","b":"100.4","B":"1.0","a":"100.6","A":"1.0"}}`)

	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		feed.applyMessage(frame)
	}
}
