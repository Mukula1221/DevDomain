package stats

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/accesslog"
)

// running 是這次啟動之後的累計，給 Prometheus 用，只會變大。
type running struct {
	codes map[int]int64
	times Times
	sum   float64 // 毫秒
	out   int64
}

func (s *Stats) count(r accesslog.Request) {
	if r.Time.Before(s.since) {
		return
	}
	host := named(s.live, r.Host)
	x := s.live[host]
	if x == nil {
		x = &running{codes: map[int]int64{}}
		s.live[host] = x
	}
	x.codes[r.Status]++
	x.out += r.Size
	if timed(r) {
		x.times.Add(r.Millis)
		x.sum += r.Millis
	}
}

// Info 是統計以外，Prometheus 也要知道的。
type Info struct {
	Version string
	Caddy   string
	Up      bool // Caddy 有沒有在跑
}

// edges 是給 Prometheus 的花費區間，毫秒。每一個都要是 limits 裡有的。全部都給的話，每個網域要多存兩倍。
var edges = []float64{5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000, 10_000, 30_000, 60_000}

func seconds(ms float64) string { return strconv.FormatFloat(ms/1000, 'f', -1, 64) }

var quoted = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// Metrics 照 Prometheus 的文字格式寫。https://prometheus.io/docs/instrumenting/exposition_formats/
func (s *Stats) Metrics(w io.Writer, info Info) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.read(); err != nil {
		return err
	}
	var b bytes.Buffer
	head := func(name, kind, help string) { fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind) }
	up := 0
	if info.Up {
		up = 1
	}
	head("devdomain_build_info", "gauge", "Versions of DevDomain and Caddy. Always 1.")
	fmt.Fprintf(&b, "devdomain_build_info{version=\"%s\",caddy_version=\"%s\"} 1\n", quoted.Replace(info.Version), quoted.Replace(info.Caddy))
	head("devdomain_caddy_up", "gauge", "Whether Caddy is running.")
	fmt.Fprintf(&b, "devdomain_caddy_up %d\n", up)

	hosts := slices.Sorted(maps.Keys(s.live))
	head("devdomain_requests_total", "counter", "Requests since DevDomain started, by host and status code. 0 and 499 mean the client left before a response.")
	for _, host := range hosts {
		for _, code := range slices.Sorted(maps.Keys(s.live[host].codes)) {
			fmt.Fprintf(&b, "devdomain_requests_total{host=\"%s\",code=\"%d\"} %d\n", quoted.Replace(host), code, s.live[host].codes[code])
		}
	}
	head("devdomain_response_bytes_total", "counter", "Response body bytes sent since DevDomain started.")
	for _, host := range hosts {
		fmt.Fprintf(&b, "devdomain_response_bytes_total{host=\"%s\"} %d\n", quoted.Replace(host), s.live[host].out)
	}
	const duration = "devdomain_request_duration_seconds"
	head(duration, "histogram", "Time to complete a request. WebSocket, event streams and aborted requests are not included.")
	for _, host := range hosts {
		x, name := s.live[host], quoted.Replace(host)
		var sofar int64
		at := 0
		for _, edge := range edges {
			for ; at < len(limits) && limits[at] <= edge; at++ {
				sofar += x.times[at]
			}
			fmt.Fprintf(&b, "%s_bucket{host=\"%s\",le=\"%s\"} %d\n", duration, name, seconds(edge), sofar)
		}
		fmt.Fprintf(&b, "%s_bucket{host=\"%s\",le=\"+Inf\"} %d\n", duration, name, x.times.total())
		fmt.Fprintf(&b, "%s_sum{host=\"%s\"} %s\n", duration, name, seconds(x.sum))
		fmt.Fprintf(&b, "%s_count{host=\"%s\"} %d\n", duration, name, x.times.total())
	}
	_, err := w.Write(b.Bytes())
	return err
}
