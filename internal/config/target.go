package config

import (
	"slices"

	"devdomain/lang"
)

// 這個檔案是網域和 port 轉送都有的設定：有哪些目標、怎麼分、連不到時怎麼辦。

// 可以選的分法。Balances 多的那幾個要看得懂請求的內容，port 轉送看不懂。
var (
	ForwardBalances = []string{"first", "round_robin", "random", "least_conn", "ip_hash"}
	Balances        = append(slices.Clone(ForwardBalances), "cookie", "header", "query")
)

// Share 是一個目標分到多少。
type Share struct {
	Weight int  `json:"weight"` // 比重，只有輪流時有用
	Off    bool `json:"off"`    // 停用，留在清單上但是不送過去
}

const maxWeight = 100

var plainShare = Share{Weight: 1}

// shareOf 是某個目標怎麼分，沒有填的照平常的。
func shareOf(shares map[string]Share, target string) Share {
	if s, ok := shares[target]; ok {
		return s
	}
	return plainShare
}

// active 是現在要送過去的目標，不含停用的。
func active(targets []string, shares map[string]Share) []string {
	return slices.DeleteFunc(slices.Clone(targets), func(t string) bool { return shareOf(shares, t).Off })
}

// Share 是某個目標怎麼分。
func (a Action) Share(target string) Share { return shareOf(a.Shares, target) }

// Share 是某個目標怎麼分。
func (f Forward) Share(target string) Share { return shareOf(f.Shares, target) }

// Active 是現在要送請求過去的目標，不含停用的。
func (a Action) Active() []string { return active(a.Targets, a.Shares) }

// Splits 是不是要在好幾個目標之間分。
func (a Action) Splits() bool { return a.Dials() && len(a.Active()) > 1 }

// Relayed 是在這台電腦上的目標，要由 devdomain-host 照原樣接過去：不是 http 的，或要在好幾個之間分的。
func (a Action) Relayed() bool { return a.Splits() || a.Type == TypePHP }

// Weights 是 Active 每一個的比重。都一樣時是 nil。
func (a Action) Weights() (out []int) {
	for _, t := range a.Active() {
		out = append(out, a.Share(t).Weight)
	}
	if len(out) == 0 || !slices.ContainsFunc(out, func(n int) bool { return n != out[0] }) {
		return nil
	}
	return out
}

// Verifies 是要不要檢查目標的憑證。public 是目標裡有外部的正式網域。
func (o Options) Verifies(public bool) bool {
	return o.VerifyTarget == VerifyOn || (o.VerifyTarget == VerifyAuto && public)
}

// tidyShares 把目標的寫法整理成跟清單上一樣，拿掉不在清單上的，還有跟平常一樣的。
func tidyShares(targets []string, shares map[string]Share, parse func(string) (Target, error)) map[string]Share {
	out := map[string]Share{}
	for name, s := range shares {
		if t, err := parse(name); err == nil && !slices.Contains(targets, name) {
			name = t.String()
		}
		if s.Weight == 0 {
			s.Weight = plainShare.Weight
		}
		if s != plainShare && slices.Contains(targets, name) {
			out[name] = s
		}
	}
	return out
}

func validateShares(targets []string, shares map[string]Share, report func(field string, msg *lang.Text)) {
	for _, t := range targets {
		if n := shareOf(shares, t).Weight; n < 1 || n > maxWeight {
			report("targets", lang.T("{target}的比重必須介於 1 到 {most}", t, maxWeight))
			return
		}
	}
	if len(active(targets, shares)) == 0 {
		report("targets", lang.T("請至少啟用一個目標"))
	}
}

// dialing 是連到目標的設定。
type dialing struct {
	balance     string
	balances    []string
	dial, retry string
	retryLeast  string
	verify      string
}

func (d dialing) validate(report func(field string, msg *lang.Text)) {
	oneOf(report, "balance", d.balance, d.balances...)
	oneOf(report, "verifyTarget", d.verify, VerifyAuto, VerifyOn, VerifyOff)
	within(report, "dialTimeout", d.dial, shortestDial, longestDial)
	within(report, "retryAfter", d.retry, d.retryLeast, longestDial)
}

const shortestDial, longestDial = "1ms", "24h"

// fitTimeouts 把 0.26.0 以前存的時間換成現在允許的。不換的話每次存檔都會被擋下來，連別的網域也不能改。
func (c *Config) fitTimeouts() {
	for i := range c.Sites {
		o := &c.Sites[i].Options
		o.DialTimeout, o.RetryAfter = fit(o.DialTimeout, DefaultOptions().DialTimeout), fit(o.RetryAfter, DefaultOptions().RetryAfter)
	}
}

// fit 的 usual 是空白和 0 的時候用的，Caddy 也把這兩種當成預設值。看不懂的照原樣，存檔時會說是哪一格。
func fit(value, usual string) string {
	if value == "" {
		return usual
	}
	d, err := ParseDuration(value)
	least, _ := ParseDuration(shortestDial)
	most, _ := ParseDuration(longestDial)
	switch {
	case err != nil:
		return value
	case d == 0:
		return usual
	case d < least:
		return shortestDial
	case d > most:
		return longestDial
	}
	return value
}

func oneOf(report func(field string, msg *lang.Text), field, value string, allowed ...string) {
	if !slices.Contains(allowed, value) {
		report(field, lang.T("「{what}」不是可以選的值", value))
	}
}

// within 檢查時間有沒有在範圍裡。
func within(report func(field string, msg *lang.Text), field, value, least, most string) {
	d, err := ParseDuration(value)
	low, _ := ParseDuration(least)
	high, _ := ParseDuration(most)
	if err != nil || d < low || d > high {
		report(field, lang.T("必須介於{min}到{max}", least, most))
	}
}
