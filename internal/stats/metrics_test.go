package stats

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/testkit/caddylog"
)

var sample = regexp.MustCompile(`^([a-z_]+)(?:\{((?:[a-z_]+="(?:[^"\\\n]|\\["\\n])*",?)*)\})? (\S+)$`)

// samples 照 Prometheus 的文字格式讀，順便檢查每一種數字前面都有說明和類型。
func samples(t *testing.T, text string) map[string]float64 {
	t.Helper()
	if !strings.HasSuffix(text, "\n") {
		t.Error("最後一行也要換行")
	}
	out, kinds, helped := map[string]float64{}, map[string]string{}, map[string]bool{}
	for line := range strings.Lines(strings.TrimSuffix(text, "\n")) {
		line = strings.TrimSuffix(line, "\n")
		if rest, ok := strings.CutPrefix(line, "# HELP "); ok {
			name, _, _ := strings.Cut(rest, " ")
			helped[name] = true
			continue
		}
		if rest, ok := strings.CutPrefix(line, "# TYPE "); ok {
			name, kind, _ := strings.Cut(rest, " ")
			if kinds[name] != "" || !helped[name] {
				t.Errorf("%s 的類型要剛好寫一次，而且在說明後面", name)
			}
			kinds[name] = kind
			continue
		}
		m := sample.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("看不懂這一行：%q", line)
		}
		base := m[1]
		for _, end := range []string{"_bucket", "_sum", "_count"} {
			if short := strings.TrimSuffix(m[1], end); kinds[short] == "histogram" {
				base = short
			}
		}
		if kinds[base] == "" {
			t.Errorf("%s 前面沒有寫類型", m[1])
		}
		n, err := strconv.ParseFloat(m[3], 64)
		if err != nil {
			t.Errorf("%q 不是數字", m[3])
		}
		key := m[1] + "{" + m[2] + "}"
		if _, twice := out[key]; twice {
			t.Errorf("%s 寫了兩次", key)
		}
		out[key] = n
	}
	return out
}

func (k *kit) metrics(info Info) map[string]float64 {
	k.t.Helper()
	var b strings.Builder
	if err := k.Metrics(&b, info); err != nil {
		k.t.Fatal(err)
	}
	return samples(k.t, b.String())
}

func TestMetrics(t *testing.T) {
	k := open(t)
	k.Stats.since = k.at.Add(-10 * time.Minute)
	k.visit(time.Hour, "shop.localhost", "/", 200, 5) // 啟動之前的不算
	k.visit(0, "shop.localhost", "/", 200, 5)
	k.visit(0, "shop.localhost", "/", 200, 40)
	k.visit(0, "shop.localhost", "/", 200, 90_000)
	k.visit(0, "shop.localhost", "/", 499, 40)
	caddylog.Append(t, k.log(), caddylog.Line(k.at, "a\"b\\c", "/", 200, 5, nil)) // 標籤裡的引號和反斜線要跳脫
	got := k.metrics(Info{Version: "0.17.0", Caddy: "v2.11.9", Up: true})
	for name, want := range map[string]float64{
		`devdomain_build_info{version="0.17.0",caddy_version="v2.11.9"}`: 1,
		`devdomain_caddy_up{}`: 1,
		`devdomain_requests_total{host="shop.localhost",code="200"}`:                  3,
		`devdomain_requests_total{host="shop.localhost",code="499"}`:                  1,
		`devdomain_requests_total{host="a\"b\\c",code="200"}`:                         1,
		`devdomain_response_bytes_total{host="shop.localhost"}`:                       400,
		`devdomain_request_duration_seconds_bucket{host="shop.localhost",le="0.005"}`: 1,
		`devdomain_request_duration_seconds_bucket{host="shop.localhost",le="0.05"}`:  2,
		`devdomain_request_duration_seconds_bucket{host="shop.localhost",le="60"}`:    2,
		`devdomain_request_duration_seconds_bucket{host="shop.localhost",le="+Inf"}`:  3,
		`devdomain_request_duration_seconds_count{host="shop.localhost"}`:             3,
		`devdomain_request_duration_seconds_sum{host="shop.localhost"}`:               90.045,
	} {
		if have, ok := got[name]; !ok || have != want {
			t.Errorf("%s 是 %v，要的是 %v", name, have, want)
		}
	}
	before := 0.0
	for _, le := range edges {
		n := got[`devdomain_request_duration_seconds_bucket{host="shop.localhost",le="`+seconds(le)+`"}`]
		if n < before {
			t.Errorf("le=%v 是累計的，不能變少", le)
		}
		before = n
	}

	if err := k.Clear(); err != nil {
		t.Fatal(err)
	}
	if n := k.metrics(Info{})[`devdomain_requests_total{host="shop.localhost",code="200"}`]; n != 3 {
		t.Errorf("清除統計之後，累計的不能變少：%v", n)
	}
	if up := k.metrics(Info{})[`devdomain_caddy_up{}`]; up != 0 {
		t.Errorf("Caddy 沒在跑是 0：%v", up)
	}
}

func TestMetricsWithTooManyHosts(t *testing.T) {
	k := open(t)
	k.Stats.since = k.at
	var lines []string
	for i := range maxHosts + 5 {
		lines = append(lines, caddylog.Line(k.at, "a"+strconv.Itoa(i)+".localhost", "/", 200, 5, nil))
	}
	caddylog.Append(t, k.log(), lines...)
	if n := k.metrics(Info{})[`devdomain_requests_total{host="other",code="200"}`]; n != 5 {
		t.Errorf("後面的要合在一起：%v", n)
	}
}
