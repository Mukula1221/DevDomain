package caddyfile

// BenchHeader 是「壓力測試」送的請求帶的記號，值要跟 BenchTokenEnv 一樣才算數。
// 回應裡的同一個標頭是 Caddy 實際連到哪個位址，不是轉出去的沒有。
const (
	BenchHeader   = "X-DevDomain-Bench"
	BenchTokenEnv = "DEVDOMAIN_BENCH_TOKEN"

	// QuietHeader 是外層告訴中間層的：這是壓力測試的請求，不要記下來，也不要複製。
	QuietHeader = "X-DevDomain-Quiet"
)

// renderBench 壓力測試的請求不寫進連線記錄，也就不會算進統計。
// 記號在執行的時候才讀，不寫進 Caddyfile。伺服器收到的要跟平常一樣，所以轉出去之前一律拿掉。
func renderBench(w *writer) {
	w.p("")
	w.p("(dd_bench) {")
	w.p("@dd_bench header %s {env.%s}", BenchHeader, BenchTokenEnv)
	w.p("log_skip @dd_bench")
	w.p("vars @dd_bench dd_quiet yes")
	w.p("header @dd_bench {")
	w.p("%s {http.reverse_proxy.upstream.hostport}", BenchHeader)
	w.p("defer")
	w.p("}")
	w.p("request_header -%s", BenchHeader)
	w.p("}")
}
