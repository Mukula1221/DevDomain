package config

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strings"
	"time"

	"devdomain/lang"
)

// 通知到哪裡。
const (
	AlertSlack   = "slack"
	AlertTeams   = "teams"
	AlertDiscord = "discord"
	AlertJSON    = "json" // 自己的網址
)

// 哪些事可以通知。
const (
	AlertCrash = "crash" // 伺服器自己停掉
	AlertFail  = "fail"  // 伺服器沒有啟動成功
	AlertCaddy = "caddy"
	AlertDown  = "down" // 目標壞掉
	AlertUp    = "up"
	AlertDisk  = "disk" // 磁碟快滿了
)

var (
	AlertPlaces = []string{"", AlertSlack, AlertTeams, AlertDiscord, AlertJSON}
	AlertKinds  = []string{AlertCrash, AlertFail, AlertCaddy, AlertDown, AlertUp, AlertDisk}
)

// ParseAlertURL 看懂要送去的網址。錯誤裡不能有網址，它等於密碼。
func ParseAlertURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	switch {
	case raw == "":
		return nil, lang.T("尚未填寫網址")
	case err != nil, u.Hostname() == "", strings.ContainsAny(raw, " \t\r\n"), u.Scheme != "https" && u.Scheme != "http":
		return nil, lang.T("網址格式錯誤，請貼上以 https:// 開頭的完整網址")
	case u.Scheme == "http" && !OnThisComputer(u):
		return nil, lang.T("http 僅限 localhost，其他網址必須使用 https")
	}
	return u, nil
}

// OnThisComputer 是不是使用者自己的電腦。
func OnThisComputer(u *url.URL) bool {
	return slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, strings.ToLower(u.Hostname()))
}

// Masked 是可以給人看的一份：通知的網址換成記號，存的時候再用 Unmask 換回來。
func (s Settings) Masked() Settings {
	s.AlertURL = mark(s.AlertURL)
	return s
}

// Unmask 把記號換回 saved 裡存著的網址。中間在別的地方改過的話記號不一樣，會留著，檢查時會說網址不對。
func (s *Settings) Unmask(saved Settings) {
	if s.AlertURL == mark(saved.AlertURL) {
		s.AlertURL = saved.AlertURL
	}
}

// mark 用內容算出來，還原前比較兩份設定時，才看得出網址不一樣。
func mark(secret string) string {
	if secret == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(secret))
	return "<set:" + hex.EncodeToString(sum[:4]) + ">"
}

func validateAlerts(s Settings, report func(field string, msg *lang.Text)) {
	if !slices.Contains(AlertPlaces, s.AlertTo) {
		report("alertTo", lang.T("「{what}」不是可以選的值", s.AlertTo))
	} else if s.AlertTo != "" {
		if _, err := ParseAlertURL(s.AlertURL); err != nil {
			report("alertUrl", lang.Wrap(err))
		}
		if len(s.AlertOn) == 0 {
			report("alertOn", lang.T("請至少選擇一種"))
		}
	}
	for _, kind := range s.AlertOn {
		if !slices.Contains(AlertKinds, kind) {
			report("alertOn", lang.T("「{what}」不是可以選的值", kind))
		}
	}
	if d, err := ParseDuration(s.AlertGroup); err != nil || d > 24*time.Hour {
		report("alertGroup", lang.T("最多 24h，例如 5m"))
	}
	if s.AlertTries < 1 || s.AlertTries > 10 {
		report("alertTries", lang.T("次數必須介於 1 到 10"))
	}
}
