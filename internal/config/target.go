package config

import (
	"slices"

	"devdomain/lang"
)

// Share 是一個目標分到多少。
type Share struct {
	Weight int  `json:"weight"` // 比重，只有輪流時有用
	Off    bool `json:"off"`    // 先不用，留在清單上但是不送請求過去
}

const maxWeight = 100

var plainShare = Share{Weight: 1}

// Share 是某個目標怎麼分，沒有填的照平常的。
func (a Action) Share(target string) Share {
	if s, ok := a.Shares[target]; ok {
		return s
	}
	return plainShare
}

// Active 是現在要送請求過去的目標，不含先不用的。
func (a Action) Active() []string {
	return slices.DeleteFunc(slices.Clone(a.Targets), func(t string) bool { return a.Share(t).Off })
}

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
func (a *Action) tidyShares() {
	out := map[string]Share{}
	for name, s := range a.Shares {
		if t, err := ParseTarget(name); err == nil && !slices.Contains(a.Targets, name) {
			name = t.String()
		}
		if s.Weight == 0 {
			s.Weight = plainShare.Weight
		}
		if s != plainShare && slices.Contains(a.Targets, name) {
			out[name] = s
		}
	}
	a.Shares = out
}

func validateShares(a Action, report func(field string, msg *lang.Text)) {
	for _, t := range a.Targets {
		if n := a.Share(t).Weight; n < 1 || n > maxWeight {
			report("targets", lang.T("{target}的比重要在 1 到 {most} 之間", t, maxWeight))
			return
		}
	}
	if len(a.Active()) == 0 {
		report("targets", lang.T("至少要留一個目標"))
	}
}
