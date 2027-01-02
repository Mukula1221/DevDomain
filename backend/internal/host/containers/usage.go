package containers

import (
	"context"
	"strconv"
	"strings"
)

// Usage 是一個正在執行的 container 用了多少。
type Usage struct {
	Engine string  `json:"engine"`
	Name   string  `json:"name"`
	CPU    float64 `json:"cpu"`    // 百分比，用到兩個核心是 200
	Memory int64   `json:"memory"` // 幾個 byte
	Limit  int64   `json:"limit"`  // 最多能用多少，沒有設定的話是整台電腦的
}

// Usages 問一次全部正在執行的，不會一直佔著。
func Usages(ctx context.Context, program string) ([]Usage, error) {
	out, err := call(ctx, program, "stats", "--no-stream", "--format", "{{.Name}}|{{.CPUPerc}}|{{.MemUsage}}")
	if err != nil {
		return nil, err
	}
	return usages(program, out), nil
}

// usages 讀懂 docker 和 podman 的寫法。剛好停掉的會寫 --，不列。
func usages(program, text string) (all []Usage) {
	for line := range strings.Lines(text) {
		part := strings.Split(strings.TrimSpace(line), "|")
		if len(part) != 3 {
			continue
		}
		cpu, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(part[1]), "%"), 64)
		used, limit, _ := strings.Cut(part[2], "/")
		memory, ok := amount(used)
		if err != nil || !ok {
			continue
		}
		most, _ := amount(limit)
		all = append(all, Usage{Engine: program, Name: strings.TrimPrefix(part[0], "/"), CPU: cpu, Memory: memory, Limit: most})
	}
	return all
}

var units = []struct {
	name string
	size float64
}{{"tib", 1 << 40}, {"gib", 1 << 30}, {"mib", 1 << 20}, {"kib", 1 << 10}, {"tb", 1e12}, {"gb", 1e9}, {"mb", 1e6}, {"kb", 1e3}, {"b", 1}}

// amount 把 40.87MiB 換成幾個 byte。
func amount(text string) (int64, bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	for _, u := range units {
		if number, ok := strings.CutSuffix(text, u.name); ok {
			n, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
			return int64(n * u.size), err == nil
		}
	}
	return 0, false
}
