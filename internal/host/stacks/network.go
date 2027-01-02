package stacks

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"devdomain/lang"
)

var (
	// compose 讀內容時就會打開的，只有這幾個欄位。volume、建置的資料夾和 secret 要啟動才會。
	opens = regexp.MustCompile(`(?:^|[\s{,"'-])(?:include|extends|env_file|label_file)["']?\s*:`)
	// 前面是冒號的是網址，不是別台電腦的資料夾
	share   = regexp.MustCompile(`(?:^|[\s"'\[{,])([\\/]{2,}([^\\/\s"',\]}]+)[\\/][^\s"',\]}]*)`)
	alias   = regexp.MustCompile(`(?:^|[\s\[{,])\*([\w-]+)`)
	anchor  = regexp.MustCompile(`(?:^|[\s\[{,])&([\w-]+)`)
	coded   = regexp.MustCompile(`(?i)\\(?:x|u00|U000000)(5c|2f)`)
	filled  = regexp.MustCompile(`\$\{(\w+)(?::?[-?+]([^{}]*))?\}|\$(\w+)`)
	value   = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?(\w+)[ \t]*[=:][ \t]*["']?([^\r\n"']*)`)
	written = regexp.MustCompile(`"[^"]*"|'[^']*'|[^\s,\[\]{}"']+`)
	after   = regexp.MustCompile(`(?:^|\s)(?:-|["'\w]+:)\s+(\S.*)$`)
)

// Far 是 path 在別台電腦分享的資料夾裡。跟使用者選的 file 在同一台的不算，WSL 在這台電腦上也不算。
func Far(path, file string) bool {
	host := hostOf(path)
	return host != "" && host != hostOf(file) && host != "wsl.localhost" && host != "wsl$"
}

func hostOf(path string) string {
	if m := share.FindStringSubmatch(path); m != nil && strings.HasPrefix(path, m[1]) {
		return strings.ToLower(m[2])
	}
	return ""
}

// OnlyLocal 確認 compose 讀這些檔案的內容時，不會去打開別台電腦分享的檔案。Windows 打開時會把登入資訊送過去，
// 而使用者只是選了檔案，還沒有說要啟動。compose 沒有設定可以關，所以執行之前先看。
//
// 這裡不是完整的 YAML，故意藏起來的寫法不一定看得出來。
func OnlyLocal(files []string) error {
	s := search{first: files[0], room: 1 << 20, values: map[string]string{}, folders: []string{filepath.Dir(files[0])}, files: slices.Clone(files)}
	env, _ := os.ReadFile(filepath.Join(s.folders[0], ".env")) // 沒有就是沒有填
	for _, m := range value.FindAllStringSubmatch(string(env), -1) {
		s.values[m[1]] = m[2]
	}
	for i := 0; i < len(s.files); i++ { // 看的時候會再加進引用到的
		text, err := os.ReadFile(s.files[i])
		if err != nil {
			continue // compose 也會讀不到，由它說原因
		}
		if far := s.look(string(text)); far != "" {
			return lang.T("compose 檔不能引用網路分享的檔案：{file}", far)
		}
	}
	return nil
}

// search 是從一個 compose 檔開始，看全部引用到的檔案。
type search struct {
	first   string
	room    int               // 換變數時總共還能多出幾個字。變數一層包一層時，全部換掉會把記憶體用完
	values  map[string]string // .env 裡的變數
	folders []string          // 相對的位置可能從哪裡算
	files   []string
}

// look 看一個檔案，回傳在別台電腦的那一個，沒有是空白。
func (s *search) look(text string) string {
	text = coded.ReplaceAllStringFunc(text, func(c string) string {
		if strings.EqualFold(c[len(c)-2:], "2f") {
			return "/"
		}
		return `\`
	})
	for raw := range strings.Lines(opened(text)) {
		raw = strings.TrimSpace(raw)
		line := s.fill(raw)
		whole := strings.ToValidUTF8(raw[:min(len(raw), 100)], "")
		if s.room < 0 { // 正常的檔案不會這樣寫
			return whole
		}
		for _, m := range share.FindAllStringSubmatch(line, -1) {
			switch {
			case !Far(m[1], s.first):
			case strings.Contains(raw, m[1]):
				return m[1]
			default: // 從變數來的。.env 裡的值不能送到畫面
				return whole
			}
		}
		names := written.FindAllString(line, -1)
		if m := after.FindStringSubmatch(line); m != nil {
			names = append(names, m[1]) // 名稱裡有空白
		}
		for _, name := range names {
			s.add(strings.Trim(name, `"'`))
		}
	}
	return ""
}

// add 記下引用的檔案，之後再看。資料夾是 project_directory，相對的位置會改從那裡算。
func (s *search) add(name string) {
	for _, folder := range slices.Clone(s.folders) {
		path := filepath.Join(folder, name)
		if filepath.IsAbs(name) {
			path = filepath.Clean(name)
		}
		info, err := os.Stat(path)
		switch {
		case err != nil:
		case info.IsDir() && !slices.Contains(s.folders, path):
			s.folders = append(s.folders, path)
		case info.Mode().IsRegular() && !slices.Contains(s.files, path):
			s.files = append(s.files, path)
			if folder := filepath.Dir(path); !slices.Contains(s.folders, folder) {
				s.folders = append(s.folders, folder)
			}
		}
	}
}

// fill 換掉一行裡的變數。預設值裡可能還有變數，所以從最裡面開始，換到沒有為止。
func (s *search) fill(line string) string {
	for range 10 {
		next := filled.ReplaceAllStringFunc(line, func(one string) string {
			m := filled.FindStringSubmatch(one)
			name := m[1] + m[3]
			got := cmp.Or(os.Getenv(name), s.values[name], m[2])
			if s.room -= len(got); s.room < 0 {
				return ""
			}
			return got
		})
		if next == line || s.room < 0 {
			return next
		}
		line = next
	}
	return line
}

// opened 是檔案裡會被打開的那幾段。值寫成 *名稱 的，真正的內容在寫 &名稱 的地方。
func opened(text string) string {
	part, names := cut(text, opens.MatchString), map[string]bool{}
	for _, m := range alias.FindAllStringSubmatch(part, -1) {
		names[m[1]] = true
	}
	return part + cut(text, func(line string) bool {
		m := anchor.FindStringSubmatch(line)
		return m != nil && names[m[1]]
	})
}

// cut 拿出符合的行，和縮排在它底下的。
func cut(text string, match func(line string) bool) string {
	var out strings.Builder
	inside := -1 // 這一段從縮排多少開始，不在裡面是 -1
	for line := range strings.Lines(text) {
		body := strings.TrimSpace(line)
		if body == "" || strings.HasPrefix(body, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if inside < 0 || indent < inside || (indent == inside && !strings.HasPrefix(body, "-")) {
			if inside = -1; !match(line) {
				continue
			}
			inside = indent
		}
		out.WriteString(strings.TrimRight(line, "\r\n") + "\n")
	}
	return out.String()
}
