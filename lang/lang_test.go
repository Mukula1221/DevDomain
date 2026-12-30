package lang

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestPick(t *testing.T) {
	for wanted, want := range map[string]Code{
		"zh-TW": "zh-TW", "zh-CN": "zh-TW", "zh_TW.UTF-8": "zh-TW", "nan-TW": "nan-TW", "pt-PT": "pt-BR", "DE-at": "de", "sv": "en", "C": "en", "": "en",
	} {
		if got := Pick(wanted); got != want {
			t.Errorf("%q 選到 %q，要是 %q", wanted, got, want)
		}
	}
	if got := Pick("sv", "ko"); got != "ko" {
		t.Errorf("前面的沒有支援時要看後面的，得到 %q", got)
	}
}

func TestFromHeader(t *testing.T) {
	for accept, want := range map[string]Code{
		"":                                    "",
		"de-DE,de;q=0.9,en;q=0.8":             "de",
		"en;q=0.5, fr;q=0.9":                  "fr",
		"sv-SE,sv;q=0.9,ja;q=0.8,en;q=0.7":    "ja",
		"*":                                   "",
		"zh-Hant-TW,zh-TW;q=0.9,en-US;q=0.8,": "zh-TW",
	} {
		if got := FromHeader(accept); got != want {
			t.Errorf("%q 選到 %q，要是 %q", accept, got, want)
		}
	}
}

func TestSpaces(t *testing.T) {
	for _, c := range []struct {
		text *Text
		want string
	}{
		{T("找不到{name}的資料夾", "shop"), "找不到 shop 的資料夾"},
		{T("找不到{name}的資料夾", "購物"), "找不到購物的資料夾"},
		{T("「{name}」不能用", "shop"), "「shop」不能用"},
		{T("有 {n} 項可以處理", 3), "有 3 項可以處理"},
		{T("{name}（{port}）", "shop", 3000), "shop（3000）"},
		{T("開｜開關"), "開"},
	} {
		if got := c.text.String(); got != c.want {
			t.Errorf("得到 %q，要是 %q", got, c.want)
		}
	}
}

func TestError(t *testing.T) {
	cause := errors.New("disk full")
	err := fmt.Errorf("外面：%w", T("無法儲存設定：{why}", cause))
	if !errors.Is(err, cause) {
		t.Error("要找得到裡面的原因")
	}
	gone := T("找不到這個專案，可能已移除")
	if !errors.Is(T("{name} 未一起啟動：{why}", "auth", gone), gone) || errors.Is(gone, T("找不到這個專案，可能已移除")) {
		t.Error("同一個變數才算同一個錯誤")
	}
	both := errors.Join(T("找不到這個資料夾"), cause)
	if got := Say(Source, both); got != "找不到這個資料夾\ndisk full" {
		t.Errorf("放在一起的錯誤要一行一個，得到 %q", got)
	}
}

func TestSaved(t *testing.T) {
	inside := T("新增 {name}", "shop")
	b, err := json.Marshal(Saved{T("還原到 {when}（{what}）", "12/28 15:04", inside)})
	if err != nil {
		t.Fatal(err)
	}
	var got Saved
	if err := json.Unmarshal(b, &got); err != nil || got.String() != "還原到 12/28 15:04（新增 shop）" {
		t.Errorf("存起來再讀要一樣，得到 %q %v", got.Text, err)
	}
	if err := json.Unmarshal([]byte("null"), &got); err != nil || got.Text != nil {
		t.Errorf("沒有內容時是空的，得到 %v %v", got.Text, err)
	}
	if b, _ := json.Marshal(Saved{T("{n} 個網域", 2)}); json.Unmarshal(b, &got) != nil || got.String() != "2 個網域" {
		t.Errorf("數字要還是數字，得到 %q", got.Text)
	}
	if err := json.Unmarshal([]byte(`["新增 {name}", []]`), &got); err != nil || got.Text == nil {
		t.Errorf("檔案被改壞也不能當掉，得到 %v %v", got.Text, err)
	}
}

// 舊版存的句子後來改了說法，每種語言都還要說得出來。
func TestSavedByOlderVersion(t *testing.T) {
	var got Saved
	if err := json.Unmarshal([]byte(`["{server}好了，花了{seconds}秒","shop 的 web","1.2"]`), &got); err != nil {
		t.Fatal(err)
	}
	if got.String() != "shop 的 web 已就緒，耗時 1.2 秒" {
		t.Errorf("得到 %q", got)
	}
	for old, now := range renamed() {
		if !slices.Equal(slot.FindAllString(old, -1), slot.FindAllString(now, -1)) {
			t.Errorf("%q 和 %q 填的內容順序不一樣", old, now)
		}
		if _, ok := words("en")[now]; !ok {
			t.Errorf("英文沒有 %q", now)
		}
	}
}

func TestPlural(t *testing.T) {
	for _, c := range []struct {
		code Code
		want string // 0、1、2、5、11、21、22、101
	}{
		{"en", "other one other other other other other other"},
		{"fr", "one one other other other other other other"},
		{"ru", "many one few many many one few one"},
		{"pl", "many one few many many many few many"},
		{"ar", "zero one two few many many many other"},
		{"ja", "other other other other other other other other"},
	} {
		var got []string
		for _, n := range []int{0, 1, 2, 5, 11, 21, 22, 101} {
			got = append(got, plural(c.code, n))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s 得到 %v，要是 %s", c.code, got, c.want)
		}
	}
}

// 每一份翻譯都讀得進來，填的內容也跟原文一樣。有沒有漏翻由 tools/check.mjs 檢查。
func TestFiles(t *testing.T) {
	names := func(s string) string {
		seen := map[string]bool{}
		for _, m := range slot.FindAllString(s, -1) {
			seen[m] = true
		}
		return fmt.Sprint(seen)
	}
	count := 0
	for _, l := range known {
		if l.Code == Source {
			continue
		}
		if _, err := fs.Stat(files, "app/"+string(l.Code)+".json"); err != nil {
			t.Errorf("少了 %s 的翻譯", l.Code)
			continue
		}
		for source, f := range words(l.Code) {
			for _, text := range append([]string{f.one}, f.each["one"], f.each["two"], f.each["few"], f.each["many"], f.each["other"]) {
				if text != "" && names(text) != names(source) && !strings.Contains(source, "{n}") {
					t.Errorf("%s 的 %q 要填的內容跟原文不一樣", l.Code, source)
				}
			}
			count++
		}
	}
	if count == 0 {
		t.Error("沒有讀到任何翻譯")
	}
}

func TestSay(t *testing.T) {
	text := T("找不到「{name}」。目前有：{names}", "shop", Join([]string{"auth", "search"}))
	if got := text.In(Source); got != "找不到「shop」。目前有：auth、search" {
		t.Errorf("原文是 %q", got)
	}
	comma := regexp.MustCompile("^web[,،] api$")
	for _, l := range known {
		got := Join([]string{"web", "api"}).In(l.Code)
		if spaced(l.Code) != (got == "web、api") || spaced(l.Code) == comma.MatchString(got) {
			t.Errorf("中文和日文用頓號，別的語言用逗號加空格，%s 得到 %q", l.Code, got)
		}
	}
	if got := Raw("主資料夾").In("de"); got != "主資料夾" {
		t.Errorf("Raw 不能翻，得到 %q", got)
	}
	var none *Text
	if none.In("de") != "" || Say("de", nil) != "" {
		t.Error("沒有內容時是空白")
	}
}
