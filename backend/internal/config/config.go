// Package config 定義 DevDomain 的設定：有哪些網域、各自要做什麼，還有整體參數。
package config

import (
	"crypto/rand"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

const (
	SchemaVersion = 1

	// ReservedDomain 留給管理畫面和憑證檢查使用。
	ReservedDomain = "devdomain.localhost"

	defaultSuffix = ".localhost"
)

// 網域的類型。
const (
	TypeProxy    = "proxy"
	TypeFiles    = "files"
	TypePHP      = "php" // .php 交給 PHP-FPM，其他的跟資料夾一樣
	TypeRedirect = "redirect"
	TypeRespond  = "respond"
	TypeProject  = "project" // 自動偵測的專案
)

// https 的處理方式。
const (
	HTTPSRedirect = "redirect"
	HTTPSBoth     = "both"
	HTTPSOff      = "off"
)

// 傳給目標的 Host 標頭。
const (
	HostAuto   = "auto"
	HostKeep   = "keep"
	HostTarget = "target"
	HostCustom = "custom"
)

// 要不要檢查目標的 https 憑證。
const (
	VerifyAuto = "auto"
	VerifyOn   = "on"
	VerifyOff  = "off"
)

type Config struct {
	Schema   int      `json:"schema"`
	Paused   bool     `json:"paused"`
	Settings Settings `json:"settings"`
	Sites    []Site   `json:"sites"`

	Forwards []Forward `json:"forwards"`
}

// Site 是一筆網域設定。Rev 每次儲存加一，用來發現「別的地方同時改了同一筆」。
type Site struct {
	ID      string   `json:"id"`
	Rev     int      `json:"rev"`
	Name    string   `json:"name"` // 畫面上叫「說明」。0.26.1 以前叫「名稱」，欄位的寫法不改，舊的設定檔才讀得到
	Domains []string `json:"domains"`
	Paused  bool     `json:"paused"`
	Action
	Rules   []Rule  `json:"rules"`
	Options Options `json:"options"`
}

// Rule 讓某個路徑底下、符合條件的請求做不一樣的事。
type Rule struct {
	Path        string      `json:"path"`
	Exact       bool        `json:"exact"` // 只有這個路徑，底下的不算
	When        []Condition `json:"when"`
	StripPrefix bool        `json:"stripPrefix"`
	Rewrite     string      `json:"rewrite"` // 把這段路徑換成別的再送出，空白是不換
	Action
}

// Action 是收到請求之後要做的事。只有跟 Type 有關的欄位會生效，其他欄位留著，
// 使用者在畫面上切換類型再切回來時，填過的內容才不會不見。
type Action struct {
	Type string `json:"type"`

	Targets []string         `json:"targets"`
	Shares  map[string]Share `json:"shares"` // 目標 → 怎麼分，沒有寫的照平常的
	Scheme  string           `json:"scheme"`

	Project string `json:"project"` // 專案的編號，從這台電腦的資料夾位置算的
	Server  string `json:"server"`  // 專案裡的哪一個 server

	Folder string `json:"folder"` // 電腦上的完整位置，或 sites 裡面的資料夾。空白是 sites 最上層
	SPA    bool   `json:"spa"`
	Browse bool   `json:"browse"`

	PHPRoot string `json:"phpRoot"` // PHP-FPM 那邊看到的同一個資料夾，在 container 裡時會不一樣。空白是跟 Folder 一樣

	RedirectTo   string `json:"redirectTo"`
	RedirectCode int    `json:"redirectCode"`
	KeepPath     bool   `json:"keepPath"`

	Body        string `json:"body"`
	Status      int    `json:"status"`
	ContentType string `json:"contentType"`
}

// Forwards 是會把請求轉給別的程式，對方可能沒有開。
func (a Action) Forwards() bool {
	return a.Dials() || a.Type == TypeProject || a.OnComputer()
}

// Dials 是會連到 Targets。
func (a Action) Dials() bool { return a.Type == TypeProxy || a.Type == TypePHP }

// HasFolder 是會給 Folder 裡的檔案。
func (a Action) HasFolder() bool { return a.Type == TypeFiles || a.Type == TypePHP }

// OnComputer 是接到電腦上的資料夾。container 看不到，要請 devdomain-host 讀。
func (a Action) OnComputer() bool { return a.HasFolder() && isAbsolute(a.Folder) }

// Actions 是整個網域和每個路徑規則要做的事，可以直接改。
func (s *Site) Actions() []*Action {
	out := []*Action{&s.Action}
	for i := range s.Rules {
		out = append(out, &s.Rules[i].Action)
	}
	return out
}

// Covers 是這筆網域管得到的。跟 Caddy 一樣，*.shop.localhost 只多一段。
func (s Site) Covers(host string) bool {
	_, rest, _ := strings.Cut(host, ".")
	return slices.Contains(s.Domains, host) || slices.Contains(s.Domains, "*."+rest)
}

type HeaderRule struct {
	Op    string `json:"op"` // set、add、remove
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Options struct {
	HTTPS  string `json:"https"`
	MinTLS string `json:"minTLS"`

	HostHeader       string `json:"hostHeader"`
	HostHeaderValue  string `json:"hostHeaderValue"`
	VerifyTarget     string `json:"verifyTarget"`
	Balance          string `json:"balance"`
	BalanceKey       string `json:"balanceKey"` // 照哪個標頭、網址參數或 cookie 固定
	DialTimeout      string `json:"dialTimeout"`
	ResponseTimeout  string `json:"responseTimeout"`
	StreamCloseDelay string `json:"streamCloseDelay"`

	WaitFor    string `json:"waitFor"`    // 沒有目標可以用時先等多久，例如伺服器正在重開。空白是不等
	RetryAfter string `json:"retryAfter"` // 壞掉的目標多久之後再試
	MaxFails   int    `json:"maxFails"`   // 幾次才算壞掉
	FailStatus string `json:"failStatus"` // 哪些狀態碼也算壞掉，例如 502 503。空白是只看有沒有回應

	HealthPath    string `json:"healthPath"` // 定時去問的路徑，空白是不問
	HealthEvery   string `json:"healthEvery"`
	HealthTimeout string `json:"healthTimeout"`
	HealthStatus  string `json:"healthStatus"` // 哪一種狀態碼算正常，例如 2xx 或 200

	Compress    bool     `json:"compress"`
	CORS        bool     `json:"cors"`
	CORSOrigins []string `json:"corsOrigins"`
	MaxBody     string   `json:"maxBody"`

	RequestHeaders  []HeaderRule `json:"requestHeaders"`
	ResponseHeaders []HeaderRule `json:"responseHeaders"`

	Username     string `json:"username"`
	PasswordHash string `json:"passwordHash"`

	AuthURL     string   `json:"authURL"`     // 打開之前先問的登入服務，空白是不問
	AuthHeaders []string `json:"authHeaders"` // 登入服務回答的哪些標頭要帶給目標。要換名稱就寫「原本的>新的」
	AuthSkip    []string `json:"authSkip"`    // 不用問的路徑
	AuthSignIn  string   `json:"authSignIn"`  // 沒登入時轉去哪裡，空白是照登入服務的回答

	Cert string `json:"cert"` // 自己的憑證的編號，空白是用 DevDomain 簽的。檔案另外存，匯出檔和變更紀錄裡都沒有

	AccessLog bool   `json:"accessLog"`
	Custom    string `json:"custom"`

	// 下面的 Caddy 沒有，由中間層做。說明在 filter.go
	Mocks []Mock `json:"mocks"`

	Network           bool     `json:"network"`
	NetworkDelay      string   `json:"networkDelay"`
	NetworkJitter     string   `json:"networkJitter"`   // 每次加減多少
	NetworkDownload   string   `json:"networkDownload"` // 每秒多少
	NetworkUpload     string   `json:"networkUpload"`
	NetworkFail       int      `json:"networkFail"`       // 百分比
	NetworkFailStatus int      `json:"networkFailStatus"` // 0 是直接斷線
	NetworkPaths      []string `json:"networkPaths"`

	Limit       bool     `json:"limit"`
	LimitCount  int      `json:"limitCount"`
	LimitPer    string   `json:"limitPer"`
	LimitBy     string   `json:"limitBy"`
	LimitHeader string   `json:"limitHeader"`
	LimitPaths  []string `json:"limitPaths"`

	Cache      bool     `json:"cache"`
	CacheFor   string   `json:"cacheFor"`
	CacheObey  bool     `json:"cacheObey"`  // 照伺服器寫的 Cache-Control
	CacheLogin bool     `json:"cacheLogin"` // 有登入資訊的也存
	CachePaths []string `json:"cachePaths"`

	Mirror        bool     `json:"mirror"`
	MirrorTarget  string   `json:"mirrorTarget"`
	MirrorTimeout string   `json:"mirrorTimeout"`
	MirrorPaths   []string `json:"mirrorPaths"`

	Replace []Replace `json:"replace"`

	ErrorPages []ErrorPage `json:"errorPages"`
}

type Settings struct {
	Protocols         []string `json:"protocols"`
	ReadHeaderTimeout string   `json:"readHeaderTimeout"`
	ReadBodyTimeout   string   `json:"readBodyTimeout"`
	WriteTimeout      string   `json:"writeTimeout"`
	IdleTimeout       string   `json:"idleTimeout"`
	MaxHeaderSize     string   `json:"maxHeaderSize"`
	GracePeriod       string   `json:"gracePeriod"`

	CAName               string `json:"caName"`
	CertLifetime         string `json:"certLifetime"`
	IntermediateLifetime string `json:"intermediateLifetime"`

	LogLevel   string `json:"logLevel"`
	LogMaxSize string `json:"logMaxSize"`
	LogKeep    int    `json:"logKeep"` // 0 是不刪除，下面幾個 Keep 也是

	HistoryKeep      int  `json:"historyKeep"`
	UpdateCheckHours int  `json:"updateCheckHours"`
	AutoDownload     bool `json:"autoDownload"` // DevDomain 有新版時先在背景下載，按更新才換上

	StatsDays    int    `json:"statsDays"`  // 統計保留幾天
	StatsPaths   int    `json:"statsPaths"` // 每個網域在每段時間最多記幾個路徑
	EventMaxSize string `json:"eventMaxSize"`
	EventKeep    int    `json:"eventKeep"`

	AlertTo     string   `json:"alertTo"`     // 出事時通知到哪裡，空白是不通知
	AlertURL    string   `json:"alertUrl"`    // 拿到的人都能送訊息，等於密碼
	AlertOn     []string `json:"alertOn"`     // 哪些事要通知
	AlertGroup  string   `json:"alertGroup"`  // 一樣的事多久合成一則
	AlertTries  int      `json:"alertTries"`  // 送不出去時最多試幾次
	InspectFor  string   `json:"inspectFor"`  // 記多久之後自己關掉，空白是不限時間
	InspectBody string   `json:"inspectBody"` // 每個內容最多留多大
	InspectFile string   `json:"inspectFile"` // 存的檔案一個最多多大，滿了換下一個
	InspectDisk string   `json:"inspectDisk"` // 全部的檔案加起來，空白是不限
	InspectHold string   `json:"inspectHold"` // 留多久，空白是不刪除
	InspectSync string   `json:"inspectSync"` // 多久存進磁碟一次
	InspectWait string   `json:"inspectWait"` // 一次寫入最多等多久
	DiskWarn    string   `json:"diskWarn"`    // 磁碟剩不到多少時提醒，0 是不提醒
	CacheSize   string   `json:"cacheSize"`   // 快取全部加起來
	MockSize    string   `json:"mockSize"`    // 每個假回應的內容
	HoldSize    string   `json:"holdSize"`    // 複製請求、用正規表示式取代時，先放在記憶體的內容

	BenchClients int    `json:"benchClients"` // 壓力測試時最多同時幾個人
	BenchTime    string `json:"benchTime"`    // 最久量多久，空白是不限時間
	BenchTimeout string `json:"benchTimeout"` // 一次最多等多久
	BenchKeep    int    `json:"benchKeep"`    // 每個網域留最近幾次

	// HostAddress 是 container 連回本機的位址。空白代表自動偵測。
	HostAddress string `json:"hostAddress"`

	GlobalOptions  string `json:"globalOptions"`
	ExtraCaddyfile string `json:"extraCaddyfile"`

	ForwardRecent  int    `json:"forwardRecent"`  // 每筆轉送留幾條最近的連線
	IssuedLifetime string `json:"issuedLifetime"` // 收 TLS 用的憑證有效多久

	ShareFor     string `json:"shareFor"`     // 分享給手機看，多久之後自己關掉
	ShareAddress string `json:"shareAddress"` // 開在這台電腦的哪個位址，空白是自動找
	LoginFor     string `json:"loginFor"`     // 登入管理畫面之後，多久要再登入一次

	DownloadLifetime string `json:"downloadLifetime"` // 簽給別的程式用的憑證有效多久
	CertWarn         string `json:"certWarn"`         // 自己的憑證剩多久時提醒，0 是不提醒

	MailOn      bool   `json:"mailOn"`
	MailPort    int    `json:"mailPort"`
	MailKeep    int    `json:"mailKeep"` // 留幾封
	MailMaxSize string `json:"mailMaxSize"`
	MailTLS     bool   `json:"mailTLS"`    // 告訴寄信的程式可以加密
	MailNotify  bool   `json:"mailNotify"` // 收到新信時，右下角跳通知
}

func Default() Config {
	return Config{Schema: SchemaVersion, Settings: DefaultSettings(), Sites: []Site{}, Forwards: []Forward{}}
}

func DefaultSettings() Settings {
	return Settings{
		Protocols:            []string{"h1", "h2", "h3"},
		ReadHeaderTimeout:    "1m",
		IdleTimeout:          "5m",
		GracePeriod:          "2s",
		CAName:               "DevDomain Local CA",
		CertLifetime:         "12h",
		IntermediateLifetime: "7d",
		LogLevel:             "INFO",
		LogMaxSize:           "5MB",
		LogKeep:              3,
		HistoryKeep:          50,
		UpdateCheckHours:     24,
		ForwardRecent:        50,
		ShareFor:             "1h",
		LoginFor:             "7d",
		DownloadLifetime:     "365d",
		CertWarn:             "14d",
		IssuedLifetime:       "30d",
		MailPort:             1025,
		MailKeep:             200,
		MailMaxSize:          "25MB",
		AutoDownload:         true,
		StatsDays:            30,
		StatsPaths:           100,
		EventMaxSize:         "1MB",
		EventKeep:            3,
		AlertOn:              []string{AlertCrash, AlertFail, AlertCaddy, AlertDisk},
		AlertGroup:           "5m",
		AlertTries:           5,
		BenchClients:         50,
		BenchTime:            "1m",
		BenchTimeout:         "10s",
		BenchKeep:            10,
		InspectFor:           "1h",
		InspectBody:          "512KB",
		InspectFile:          "1GB",
		InspectDisk:          "10GB",
		InspectHold:          "7d",
		InspectSync:          "1s",
		InspectWait:          "2s",
		DiskWarn:             "5GB",
		CacheSize:            "100MB",
		MockSize:             "256KB",
		HoldSize:             "10MB",
	}
}

func NewSite() Site {
	return Site{
		Domains: []string{},
		Action:  NewAction(),
		Rules:   []Rule{},
		Options: DefaultOptions(),
	}
}

func NewAction() Action {
	return Action{
		Type:         TypeProxy,
		Targets:      []string{},
		Shares:       map[string]Share{},
		Scheme:       "http",
		RedirectCode: 302,
		KeepPath:     true,
		Browse:       true,
		Status:       200,
		ContentType:  "text/plain; charset=utf-8",
	}
}

func DefaultOptions() Options {
	return Options{
		HTTPS:        HTTPSRedirect,
		HostHeader:   HostAuto,
		VerifyTarget: VerifyAuto,
		Balance:      "first",
		DialTimeout:  "3s",
		// 熱更新用的連線一斷，正在開發的頁面就會整頁重新載入，所以改設定時先留著舊連線。
		StreamCloseDelay: "24h",
		RetryAfter:       "2s",
		MaxFails:         1,
		HealthEvery:      "10s",
		HealthTimeout:    "5s",
		HealthStatus:     "2xx",
		Compress:         true,
		CORSOrigins:      []string{},
		RequestHeaders:   []HeaderRule{},
		ResponseHeaders:  []HeaderRule{},
		AccessLog:        true,

		Mocks:         []Mock{},
		AuthHeaders:   []string{},
		AuthSkip:      []string{},
		NetworkPaths:  []string{},
		LimitCount:    60,
		LimitPer:      "1m",
		LimitBy:       LimitIP,
		LimitPaths:    []string{},
		CacheFor:      "5m",
		CacheObey:     true,
		CachePaths:    []string{},
		MirrorTimeout: "30s",
		MirrorPaths:   []string{},
		Replace:       []Replace{},
		ErrorPages:    []ErrorPage{},
	}
}

// 讀 JSON 時從預設值開始填，舊版設定檔少了新欄位也讀得進來。

func (s *Site) UnmarshalJSON(b []byte) error {
	type plain Site
	v := plain(NewSite())
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = Site(v)
	// 只有一個目標時沒有在分，存著的可能是舊的預設。不換掉的話，之後加第二個目標就會用到
	if len(s.Targets) < 2 && !slices.ContainsFunc(s.Rules, func(r Rule) bool { return len(r.Targets) > 1 }) {
		s.Options.Balance = DefaultOptions().Balance
	}
	return nil
}

func (r *Rule) UnmarshalJSON(b []byte) error {
	type plain Rule
	v := plain(Rule{When: []Condition{}, Action: NewAction()})
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*r = Rule(v)
	return nil
}

func (c *Config) UnmarshalJSON(b []byte) error {
	type plain Config
	v := plain(Default())
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*c = Config(v)
	return nil
}

// Clone 回傳完全獨立的一份，改了不會影響原本的。
func (c Config) Clone() Config {
	b, err := json.Marshal(c)
	if err != nil {
		panic(err) // 結構裡只有基本型別，不會發生
	}
	var out Config
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return out
}

// SiteIndex 用 ID 或任一個網域找出是第幾筆，找不到回傳 -1。
func (c Config) SiteIndex(key string) int {
	for i, s := range c.Sites {
		if s.ID == key {
			return i
		}
	}
	domain, err := NormalizeDomain(key)
	if err != nil {
		return -1
	}
	for i, s := range c.Sites {
		for _, d := range s.Domains {
			if d == domain {
				return i
			}
		}
	}
	return -1
}

// Title 是畫面和訊息裡稱呼這筆網域的名字。
func (s Site) Title() string {
	if len(s.Domains) > 0 {
		return s.Domains[0]
	}
	return s.ID // 存過的一定有網域，不會走到這裡
}

// URL 是打開某個網域的網址。不是開在預設的 port 時要帶 port。
func (s Site) URL(domain string, ports Ports) string {
	if s.Options.HTTPS == HTTPSOff {
		return PlainURL(domain, ports.HTTP)
	}
	return SecureURL(domain, ports.HTTPS)
}

// SecureURL 是網域的 https 網址。不是開在 443 時要帶 port。
func SecureURL(domain string, port int) string { return address("https", domain, port, 443) }

// PlainURL 是只用 http 的網域的網址。
func PlainURL(domain string, port int) string { return address("http", domain, port, 80) }

func address(scheme, domain string, port, standard int) string {
	if port != standard && port != 0 { // 0 是還不知道，當成平常的
		domain += ":" + strconv.Itoa(port)
	}
	return scheme + "://" + domain
}

func NewID() string {
	return strings.ToLower(rand.Text()[:8])
}
