// Package caddy 是背後真正收請求的 Caddy。其他程式只透過這裡用 Caddy，不用知道設定檔怎麼寫、怎麼控制。
//
// 跟 Caddy 有關的都放在這個資料夾：
//   - caddyfile：把 DevDomain 的設定寫成 Caddy 的設定檔
//   - command：執行 Caddy 的執行檔，例如檢查設定、算密碼雜湊
//   - importing：讀使用者自己寫的 Caddyfile，換成 DevDomain 的網域
//   - versions：查新版、下載、切換、退回
//   - supervisor：看守 Caddy，意外結束就重開
//
// 之後要多支援一種伺服器軟體的話，照 Server 有的功能再寫一套就好。node tools/check.mjs 會檢查有沒有人繞過這裡。
package caddy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"devdomain/internal/caddy/caddyfile"
	"devdomain/internal/caddy/command"
	"devdomain/internal/caddy/importing"
	"devdomain/internal/caddy/versions"
	"devdomain/internal/config"
	"devdomain/internal/moving"
	"github.com/Mukula1221/Gokula/filesys"
)

type (
	// Env 是跟執行環境有關的值，不屬於使用者的設定。
	Env = caddyfile.Env
	// CertFiles 是使用者自己的憑證放在哪裡。
	CertFiles = caddyfile.CertFiles
	// Output 是寫好的設定檔。
	Output = caddyfile.Output
	// Source 是下載 Caddy 的地方。
	Source = versions.Source
	// VersionStatus 是給使用者看的版本狀況。
	VersionStatus = versions.Status
)

// TrustPath 是檢查瀏覽器有沒有信任憑證用的網址路徑。
const TrustPath = caddyfile.TrustPath

// BenchHeader 是壓力測試送的請求帶的記號，值要是 Options.BenchToken。回應裡的是 Caddy 實際連到哪個位址。
const BenchHeader = caddyfile.BenchHeader

// Caddy 和中間層（internal/filter）說話用的標頭，各自的說明在 caddyfile/filter.go。
const (
	SiteHeader  = caddyfile.SiteHeader
	AutoSite    = caddyfile.AutoSite
	UpHeader    = caddyfile.UpHeader
	DropHeader  = caddyfile.DropHeader
	QuietHeader = caddyfile.QuietHeader
)

// GitHub 從 Caddy 官方的發布頁下載。proxy 空白代表直接連線。
func GitHub(proxy string) (Source, error) { return versions.GitHub(proxy) }

// Options 是 Caddy 的東西放在哪裡。
type Options struct {
	DataDir string // 憑證、下載的版本和設定檔
	RunDir  string // 控制用的 socket
	Seed    string // image 裡附的執行檔
	Source  Source // 從哪裡下載新版

	BenchToken string // 壓力測試的請求要帶的記號
}

// Server 是背後的 Caddy。
type Server struct {
	Versions *versions.Manager
	o        Options
	admin    *admin
}

func Open(o Options) (*Server, error) {
	v, err := versions.Open(filepath.Join(o.DataDir, "devdomain"), o.Seed, o.Source)
	if err != nil {
		return nil, err
	}
	s := &Server{Versions: v, o: o}
	s.admin = newAdmin(s.socket())
	return s, nil
}

func (s *Server) socket() string { return filepath.Join(s.o.RunDir, "caddy.sock") }

// file 是 Caddy 啟動時讀的設定檔。
func (s *Server) file() string { return filepath.Join(s.o.DataDir, "devdomain", "Caddyfile") }

// env 是執行 Caddy 時的環境變數。憑證跟著 XDG_DATA_HOME 存進 volume。
func (s *Server) env() []string {
	return append(os.Environ(), "XDG_DATA_HOME="+s.o.DataDir, "XDG_CONFIG_HOME="+s.o.RunDir, caddyfile.BenchTokenEnv+"="+s.o.BenchToken)
}

// RootCert 是根憑證放在哪裡。第一次啟動時才會產生。
func (s *Server) RootCert() string {
	return filepath.Join(s.o.DataDir, "caddy", "pki", "authorities", "local", "root.crt")
}

// Render 把設定寫成 Caddy 的設定檔。
func (s *Server) Render(c config.Config, env Env) Output {
	env.AdminSocket = s.socket()
	return caddyfile.Render(c, env)
}

// RenderSite 只寫一筆網域，給編輯畫面預覽。
func (s *Server) RenderSite(site config.Site, allPaused bool, env Env) string {
	return caddyfile.RenderSite(site, allPaused, env)
}

// Apply 換成新設定，不會中斷連線。Caddy 不接受時會繼續用原本的。
// Caddy 沒在跑時 running 是 false，只用執行檔檢查，等下次啟動再生效。
func (s *Server) Apply(ctx context.Context, out Output) (running bool, err error) {
	err = s.admin.load(ctx, out.Text)
	if errors.Is(err, ErrDown) {
		bin, _ := s.Versions.Active()
		return false, s.check(ctx, bin, out)
	}
	return err == nil, explain(err, out)
}

// Check 看某個下載好的版本接不接受這份設定。
func (s *Server) Check(ctx context.Context, version string, out Output) error {
	bin, err := s.Versions.Binary(version)
	if err != nil {
		return err
	}
	return s.check(ctx, bin, out)
}

func (s *Server) check(ctx context.Context, bin string, out Output) error {
	return explain(command.Validate(ctx, bin, s.env(), out.Text), out)
}

// Save 寫出下次啟動要讀的設定檔。
func (s *Server) Save(out Output) error {
	return filesys.WriteFile(s.file(), []byte(out.Text), 0o600)
}

// Saved 是有沒有寫過設定檔。
func (s *Server) Saved() bool {
	_, err := os.Stat(s.file())
	return err == nil
}

// Command 是怎麼執行現在用的這一版。
func (s *Server) Command() (bin string, args, env []string) {
	bin, _ = s.Versions.Active()
	return bin, []string{"run", "--config", s.file(), "--adapter", "caddyfile"}, s.env()
}

// Exec 把目前的程式換成 Caddy。成功的話不會回來。
func (s *Server) Exec() error {
	bin, args, env := s.Command()
	return syscall.Exec(bin, append([]string{"caddy"}, args...), env)
}

// ReadCaddyfile 看使用者自己寫的 Caddyfile 裡有哪些網域。
func (s *Server) ReadCaddyfile(ctx context.Context, text string, names *moving.Namer) (moving.Plan, error) {
	bin, _ := s.Versions.Active()
	return importing.Read(ctx, func(ctx context.Context, text string) (string, error) { return command.Adapt(ctx, bin, text) }, text, names)
}

// Running 看 Caddy 有沒有回應。
func (s *Server) Running(ctx context.Context) bool { return s.admin.running(ctx) }

// Stop 讓 Caddy 正常結束。
func (s *Server) Stop(ctx context.Context) error { return s.admin.stop(ctx) }

// HashPassword 算密碼雜湊，設定檔裡只能放雜湊。
func (s *Server) HashPassword(ctx context.Context, plain string) (string, error) {
	bin, _ := s.Versions.Active()
	return command.HashPassword(ctx, bin, plain)
}
