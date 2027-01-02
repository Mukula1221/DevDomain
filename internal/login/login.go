// Package login 是管理畫面的密碼：存雜湊、記住登入過的瀏覽器、給程式用的 token。
// 跟設定分開存。設定會匯出，也會留在變更紀錄，還原舊的設定時，密碼不應該跟著變。
package login

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

const (
	// Shortest 是密碼至少幾個字。
	Shortest = 8
	longest  = 200 // byte

	// OWASP 對 PBKDF2-HMAC-SHA256 的建議：https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html
	rounds = 600_000

	freeTries    = 3 // 連續錯幾次之後開始要等
	longestWait  = time.Minute
	mostSessions = 100
)

var (
	ErrWrong = lang.T("密碼錯誤")
	// ErrWait 是錯太多次，要等一下才能再試。
	ErrWait = lang.T("密碼錯誤次數過多，請稍後再試")
	errSize = lang.T("密碼至少需要{least}個字", Shortest)
)

// Login 每次都讀檔案，指令改了密碼，正在跑的管理程式馬上就知道。
type Login struct {
	file   string
	now    func() time.Time
	rounds int

	checking sync.Mutex // 一次只算一個，同時送一堆也不會把處理器用完
	failed   int        // 連續錯了幾次
	next     time.Time  // 什麼時候可以再試
}

type stored struct {
	Password *hashed   `json:"password,omitempty"`
	Token    string    `json:"token,omitempty"`    // 雜湊
	Sessions []session `json:"sessions,omitempty"` // 登入過的瀏覽器
}

type hashed struct {
	Salt   []byte `json:"salt"`
	Hash   []byte `json:"hash"`
	Rounds int    `json:"rounds"` // 之後調高時，舊的照樣認得
}

type session struct {
	Hash  string    `json:"hash"`
	Until time.Time `json:"until"`
}

func Open(file string) *Login { return &Login{file: file, now: time.Now, rounds: rounds} }

func (l *Login) read() (data stored, err error) {
	b, err := os.ReadFile(l.file)
	if errors.Is(err, fs.ErrNotExist) {
		return data, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &data)
	}
	if err != nil {
		return stored{}, lang.T("無法讀取密碼檔案，請執行 devdomain password 重設：{why}", err)
	}
	return data, nil
}

// change 讀出來改完再存。指令和網頁可能同時在改。
// 檔案壞掉時只有重設和拿掉密碼可以蓋過去（fresh），其他的蓋過去會把密碼弄不見。
func (l *Login) change(fresh bool, edit func(*stored)) error {
	unlock, err := filesys.Lock(l.file + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	data, err := l.read()
	if err != nil && !fresh {
		return err
	}
	edit(&data)
	data.Sessions = slices.DeleteFunc(data.Sessions, func(s session) bool { return !l.now().Before(s.Until) })
	data.Sessions = data.Sessions[max(0, len(data.Sessions)-mostSessions):]
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return filesys.WriteFile(l.file, b, 0o600)
}

// On 是有沒有設密碼。讀不出來時當成有，不然弄壞檔案就能進來。
func (l *Login) On() (bool, error) {
	data, err := l.read()
	return err != nil || data.Password != nil, err
}

// HasToken 是有沒有產生過給程式用的 token。
func (l *Login) HasToken() bool {
	data, _ := l.read() // 讀不出來時，On 會說明
	return data.Token != ""
}

func (l *Login) hash(plain string, salt []byte, rounds int) ([]byte, error) {
	return pbkdf2.Key(sha256.New, plain, salt, rounds, sha256.Size)
}

// Set 設定密碼。原本登入的全部失效，懷疑被別人登入時，改密碼才有用。
func (l *Login) Set(plain string) error {
	if utf8.RuneCountInString(plain) < Shortest || len(plain) > longest {
		return errSize
	}
	h := &hashed{Salt: make([]byte, 16), Rounds: l.rounds}
	rand.Read(h.Salt) // 不會失敗
	var err error
	if h.Hash, err = l.hash(plain, h.Salt, h.Rounds); err != nil {
		return err
	}
	return l.change(true, func(s *stored) { s.Password, s.Sessions = h, nil })
}

// Off 拿掉密碼。
func (l *Login) Off() error {
	return l.change(true, func(s *stored) { s.Password, s.Sessions = nil, nil })
}

// Check 看密碼對不對。錯太多次時回傳 ErrWait 和還要等多久，這時候對的也不收。
func (l *Login) Check(plain string) (wait time.Duration, err error) {
	l.checking.Lock()
	defer l.checking.Unlock()
	if wait := l.next.Sub(l.now()); wait > 0 {
		return wait, ErrWait
	}
	data, err := l.read()
	if err != nil {
		return 0, err
	}
	if data.Password != nil && len(plain) <= longest {
		got, err := l.hash(plain, data.Password.Salt, data.Password.Rounds)
		if err != nil {
			return 0, err
		}
		if subtle.ConstantTimeCompare(got, data.Password.Hash) == 1 {
			l.failed = 0
			return 0, nil
		}
	}
	if l.failed++; l.failed >= freeTries {
		l.next = l.now().Add(min(time.Second<<min(l.failed-freeTries, 10), longestWait))
	}
	return 0, ErrWrong
}

// Failed 是連續錯了幾次。
func (l *Login) Failed() int {
	l.checking.Lock()
	defer l.checking.Unlock()
	return l.failed
}

// Generate 是隨機的密碼，用指令重設時用。
func Generate() string {
	s := rand.Text()
	return s[:5] + "-" + s[5:10] + "-" + s[10:15] + "-" + s[15:20]
}

// secret 本身就夠長夠亂，用一般的雜湊就好。
func fingerprint(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func same(hash, secret string) bool {
	return hash != "" && secret != "" && subtle.ConstantTimeCompare([]byte(hash), []byte(fingerprint(secret))) == 1
}

// Begin 記住一個登入，回傳要放在 cookie 的值。
func (l *Login) Begin(lifetime time.Duration) (cookie string, err error) {
	cookie = rand.Text()
	return cookie, l.change(false, func(s *stored) {
		s.Sessions = append(s.Sessions, session{fingerprint(cookie), l.now().Add(lifetime)})
	})
}

// Signed 看 cookie 是不是還在登入中。
func (l *Login) Signed(cookie string) bool {
	data, err := l.read()
	return err == nil && slices.ContainsFunc(data.Sessions, func(s session) bool { return same(s.Hash, cookie) && l.now().Before(s.Until) })
}

// End 登出。
func (l *Login) End(cookie string) error {
	return l.change(false, func(s *stored) {
		s.Sessions = slices.DeleteFunc(s.Sessions, func(x session) bool { return same(x.Hash, cookie) })
	})
}

// NewToken 產生給程式用的 token，舊的失效。只有這一次看得到，存的是雜湊。
func (l *Login) NewToken() (string, error) {
	token := "dd_" + rand.Text()
	return token, l.change(false, func(s *stored) { s.Token = fingerprint(token) })
}

func (l *Login) DropToken() error { return l.change(false, func(s *stored) { s.Token = "" }) }

// Allows 看是不是給程式用的 token。
func (l *Login) Allows(token string) bool {
	data, err := l.read()
	return err == nil && same(data.Token, token)
}
