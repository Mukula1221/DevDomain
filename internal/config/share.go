package config

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"

	"devdomain/internal/mask"
	"devdomain/lang"
)

// Removed 是匯出檔裡拿掉的 token。匯出檔可能給用別種語言的人，所以不寫中文。
const Removed = "<removed>"

// isRemoved 0.13 以前用的是給 AI 看的那種標記。
func isRemoved(value string) bool { return value == Removed || value == mask.Secret }

// Shared 是可以給別人的一份：登入的密碼、標頭裡的 token、這台電腦的位址和資料夾的位置、通知的網址都拿掉。其他的照原樣，包含自己寫的 Caddyfile 指令。
func (c Config) Shared() Config {
	out := c.Clone()
	Normalize(&out)
	out.Settings.HostAddress = ""
	out.Settings.AlertTo, out.Settings.AlertURL = "", ""
	for i := range out.Sites {
		for _, a := range out.Sites[i].Actions() {
			if isAbsolute(a.Folder) || onNetwork(a.Folder) {
				a.Folder = ""
			}
			if driveRE.MatchString(a.PHPRoot) { // container 裡的位置每個人都一樣，留著
				a.PHPRoot = ""
			}
		}
		o := &out.Sites[i].Options
		o.PasswordHash, o.Cert = "", "" // 憑證的編號在別台電腦上沒有意義
		for _, h := range o.headers() {
			if h.Value != "" && mask.SecretHeader(h.Name, h.Value) {
				h.Value = Removed
			}
		}
		o.hideMocks()
	}
	return out
}

// Refill 把 Shared 拿掉的補回來：current 有同一筆網域，而且送去的地方一樣，就沿用。
// 補不回來的先暫停，不然本來要登入的網站會變成誰都打得開。電腦上的資料夾也要跟現在的一樣，才會直接打開。回傳先暫停的網域。
func (c *Config) Refill(current Config) []string {
	waiting := []string{}
	Normalize(c)
	c.Settings.HostAddress = current.Settings.HostAddress // localhost 的目標會連到這裡，不能照檔案的
	// 檔案可能是別人給的，不能把這台電腦的事送去檔案裡寫的地方
	c.Settings.AlertTo, c.Settings.AlertURL = current.Settings.AlertTo, current.Settings.AlertURL
	// 全域選項可以把請求的記錄送到別台主機，裡面有標頭
	trusted := c.Settings.GlobalOptions == current.Settings.GlobalOptions
	for i := range c.Sites {
		s := &c.Sites[i]
		j, mine := current.twin(*s), Site{}
		if j >= 0 {
			mine = current.Sites[j]
		}
		known := s.refillFolders(mine)
		// 檔案可能是別人給的，只有網域同名。不比對的話，這台電腦的 token 會送到檔案裡寫的主機
		if j >= 0 && trusted && s.sendsTo() == mine.sendsTo() {
			s.Options.refill(mine.Options)
		}
		s.Options.refillMocks(mine.Options)
		if s.Options.MirrorTarget != mine.Options.MirrorTarget || !mine.Options.Mirror { // 不先關掉的話，每個請求連同 cookie 都會送過去
			s.Options.Mirror = false
		}
		// 登入服務收得到每個請求的 cookie。跟現在的不一樣時不能直接用，也不能拿掉，拿掉就誰都打得開
		if s.Options.AuthURL != "" && s.Options.AuthURL != mine.Options.AuthURL {
			known = false
		}
		if s.Options.Cert == "" && j >= 0 && slices.Equal(s.Domains, mine.Domains) {
			s.Options.Cert = mine.Options.Cert
		}
		if !known || s.Options.incomplete() {
			s.Paused = true
			waiting = append(waiting, s.Title())
		}
	}
	return waiting
}

// twin 找出 c 裡的同一筆網域。編號對不上時看網域，例如在兩台電腦各自新增的。
func (c Config) twin(s Site) int {
	for _, key := range slices.Concat([]string{s.ID}, s.Domains) {
		if i := c.SiteIndex(key); i >= 0 {
			return i
		}
	}
	return -1
}

// refillFolders 補回拿掉的資料夾，mine 是現在的同一筆。每個都跟現在的一樣時回傳 true。
func (s *Site) refillFolders(mine Site) (known bool) {
	before := map[string]Action{"": mine.Action}
	for _, r := range mine.Rules {
		before[r.Key()] = r.Action
	}
	known = true
	for i, a := range s.Actions() {
		at := ""
		if i > 0 {
			at = s.Rules[i-1].Key()
		}
		old := before[at]
		if a.Folder == "" && isAbsolute(old.Folder) {
			a.Folder = old.Folder
		}
		if a.Type == TypePHP && a.PHPRoot == "" && a.Folder == old.Folder && driveRE.MatchString(old.PHPRoot) {
			a.PHPRoot = old.PHPRoot
		}
		if a.HasFolder() && (a.Folder == "" || a.OnComputer()) && !(old.OnComputer() && old.Folder == a.Folder) {
			known = false
		}
	}
	return known
}

// sendsTo 是請求會送到哪裡：目標、專案或資料夾，路徑規則的，還有自訂指令。
func (s Site) sendsTo() string {
	out := []string{s.Options.Custom, s.Options.AuthURL} // 登入服務也收得到加上去的標頭
	add := func(a Action) {
		out = append(out, a.Type, a.Scheme, strings.Join(a.Targets, " "), a.Project, a.Server)
		if a.HasFolder() {
			out = append(out, a.Folder)
		}
	}
	add(s.Action)
	for _, r := range s.Rules {
		out = append(out, r.Path)
		add(r.Action)
	}
	return strings.Join(out, "\n")
}

func (o *Options) headers() (out []*HeaderRule) {
	for _, list := range [][]HeaderRule{o.RequestHeaders, o.ResponseHeaders} {
		for i := range list {
			out = append(out, &list[i])
		}
	}
	return out
}

// incomplete 是不是還有沒填的密碼或 token。
func (o Options) incomplete() bool {
	return (o.Username != "" && o.PasswordHash == "") || slices.ContainsFunc(o.headers(), func(h *HeaderRule) bool { return isRemoved(h.Value) })
}

func (o *Options) refill(from Options) {
	if o.PasswordHash == "" && o.Username == from.Username { // 帳號不一樣，就不是同一組密碼
		o.PasswordHash = from.PasswordHash
	}
	for _, x := range []struct{ into, from []HeaderRule }{{o.RequestHeaders, from.RequestHeaders}, {o.ResponseHeaders, from.ResponseHeaders}} {
		for i := range x.into {
			h := &x.into[i]
			if !isRemoved(h.Value) {
				continue
			}
			same := func(y HeaderRule) bool { return y.Op == h.Op && strings.EqualFold(y.Name, h.Name) }
			j := i // 同一個標頭可能新增兩次，先看同樣位置的
			if j >= len(x.from) || !same(x.from[j]) {
				j = slices.IndexFunc(x.from, same)
			}
			if j >= 0 {
				h.Value = x.from[j].Value
			}
		}
	}
}

// Decode 讀匯出檔。隨便一個 JSON 檔都會被讀成空的設定，所以要先確認是不是 DevDomain 匯出的。
func Decode(r io.Reader) (Config, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return Config{}, err
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")) // 記事本和舊版 PowerShell 會在開頭加上 BOM
	var shape struct {
		Schema int             `json:"schema"`
		Sites  json.RawMessage `json:"sites"`
	}
	if err := json.Unmarshal(b, &shape); err != nil || shape.Schema < 1 || shape.Sites == nil {
		return Config{}, lang.T("這不是 DevDomain 匯出的設定檔")
	}
	if shape.Schema > SchemaVersion {
		return Config{}, lang.T("這份設定檔是比較新的 DevDomain 匯出的，請先更新 DevDomain")
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, lang.T("設定檔內容錯誤：{why}", err)
	}
	c.fitTimeouts()
	return c, nil
}
